#!/usr/bin/env bash
# VM 介质导入修复版；在能够管理目标集群的 Linux 终端运行。
# 新导入：bash vm-image-import-fixed.sh
# 续跑：bash vm-image-import-fixed.sh --resume /root/vm-media-import-runs/import-...
# 修复已登记介质：bash vm-image-import-fixed.sh --repair-existing
# 手动清理临时对象：bash vm-image-import-fixed.sh --cleanup /root/vm-media-import-runs/import-...
# 本机依赖：Bash、Python >= 3.8、kubectl；无须 jq/curl。
# 已预填 Windows 10 1903 x64 安装 ISO，并关联已导入的 VirtIO 0.1.271 驱动；不调用 qemu-img，不做 QEMU/VM 启动验证。
# ISO 仍执行 CDI 导入和 SHA256 内容校验。
# 摘要计算定时输出耗时，CDI显示实际进度及容器日志，输出同步到任务import.log。
# 镜像文件必须已放到 SRC_NODE 节点的 SRC_FILE 路径。
# 支持 Secret 直接挂载，以及已核对的 private-runtime-config 初始化复制方式。
# 自动授予 Resource 读取及通过 CDI 克隆本次源 PVC、关联驱动 PVC 的权限。
# 导入后清理临时 Pod/Service/NetworkPolicy，保留源 DV/PVC、namespace、RBAC 和备份。
# 不安装 CDI，不创建测试 VM，不修改业务代码，不重写初始化命令。
set +x
set -Eeuo pipefail
trap 'rc=$?; printf "\n[失败] 启动阶段，第 %s 行，退出码 %s。请检查 Bash/Python3。\n" "$LINENO" "$rc" >&2; exit "$rc"' ERR

# ==================== 只修改此参数区 ====================
export KUBE_CONFIG_FILE="${KUBE_CONFIG_FILE:-${KUBECONFIG:-${HOME}/.kube/config}}" # 单个 kubeconfig 文件
export KUBE_CONTEXT="${KUBE_CONTEXT:-}"               # 留空使用此 kubeconfig 当前 context
export SRC_NODE="${SRC_NODE:-master1}"
export SRC_FILE="${SRC_FILE:-/home/ani/cn_windows_10_consumer_editions_version_1903_x64_dvd_8f05241d.iso}"
export STORAGE_CLASS="${STORAGE_CLASS:-ani-block}"
export TOOL_IMAGE="${TOOL_IMAGE:-registry.ani.internal.local/library/busybox:1.37.0}"

# DISK_IMAGE=qcow2/raw 系统盘；INSTALL_ISO=安装盘；DRIVER_ISO=VirtIO 驱动盘
export KIND="${KIND:-INSTALL_ISO}"
export SIZE="${SIZE:-8Gi}"                            # DISK_IMAGE 按 raw/qcow2 虚拟容量填写
export MEDIA_KEY="${MEDIA_KEY:-windows-10-1903-x64-install-iso}"
export MEDIA_NAME="${MEDIA_NAME:-Windows 10 1903 x64 Consumer Editions ISO}"
export OS_FAMILY="${OS_FAMILY:-windows}"
export OS_VERSION="${OS_VERSION:-10-1903}"
export ARCHITECTURE="${ARCHITECTURE:-amd64}"
export FIRMWARE="${FIRMWARE:-uefi}"
if [[ $KIND == INSTALL_ISO && $OS_FAMILY == windows ]]; then
  export DRIVER_KEY="${DRIVER_KEY:-virtio-win-0.1.271-amd64}"
else
  export DRIVER_KEY="${DRIVER_KEY:-}"                  # Linux、驱动 ISO 默认不关联 Windows 驱动
fi

export RESOURCE_NS="${RESOURCE_NS:-ani-system}"
export RESOURCE_DEPLOY="${RESOURCE_DEPLOY:-ani-resource-service}"
export RUNTIME_SECRET="${RUNTIME_SECRET:-ani-resource-governance-runtime}"
export VM_CONFIG_KEY="${VM_CONFIG_KEY:-vm.json}"
export TENANT_NAMESPACE="${TENANT_NAMESPACE:-}"        # 工具包补 VM 权限的目标；空为当前已有 ANI 租户

# API 查询可选，默认跳过，不影响导入和目录登记。需要查询时改为 true，
# 再填写 GOV_API；令牌会在运行时隐藏输入，也可通过 ANI_TOKEN 环境变量提供。
export VERIFY_API="${VERIFY_API:-false}"
export GOV_API="${GOV_API:-}"
export API_CA_FILE="${API_CA_FILE:-}"

export MEDIA_NS="${MEDIA_NS:-}"
export PVC="${PVC:-windows-10-1903-install-source}"
export WORK_ROOT="${WORK_ROOT:-${HOME}/vm-media-import-runs}"
export POD_READY_TIMEOUT="${POD_READY_TIMEOUT:-180}"
export IMPORT_TIMEOUT="${IMPORT_TIMEOUT:-2700}"
export HASH_TIMEOUT="${HASH_TIMEOUT:-1800}"
export ROLLOUT_TIMEOUT="${ROLLOUT_TIMEOUT:-300}"
export API_VERIFY_TIMEOUT="${API_VERIFY_TIMEOUT:-120}"
export REQUEST_TIMEOUT="${REQUEST_TIMEOUT:-60}"
# ==================== 参数区结束 ========================

command -v python3 >/dev/null || { echo '[失败] 缺少 python3'; exit 1; }
export VM_IMPORT_SCRIPT="${BASH_SOURCE[0]}"
exec python3 - "$@" <<'PY'
import base64
from contextlib import closing
import datetime
import getpass
import json
import os
from pathlib import Path, PurePosixPath
import re
import shlex
import shutil
import signal
import ssl
import struct
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

os.umask(0o077)
E = os.environ
STEP = '0/9 初始化'
WORK = None
LOG = None
K = []
NS = ''
PVC = ''
SOURCE_POD = ''
HASH_POD = ''
TOKEN = ''
LOG_LOCK = threading.Lock()
STATE = {'secret_updated': False, 'rollout_completed': False,
         'api_verified': False, 'objects': {}}
MODE = 'import'
PARAMETERS = (
    'KUBE_CONFIG_FILE', 'KUBE_CONTEXT', 'SRC_NODE', 'SRC_FILE', 'STORAGE_CLASS',
    'TOOL_IMAGE', 'KIND', 'SIZE', 'MEDIA_KEY', 'MEDIA_NAME', 'OS_FAMILY', 'OS_VERSION',
    'ARCHITECTURE', 'FIRMWARE', 'DRIVER_KEY', 'RESOURCE_NS', 'RESOURCE_DEPLOY',
    'RUNTIME_SECRET', 'VM_CONFIG_KEY', 'VERIFY_API', 'GOV_API', 'API_CA_FILE',
    'MEDIA_NS', 'PVC', 'WORK_ROOT', 'POD_READY_TIMEOUT', 'IMPORT_TIMEOUT',
    'HASH_TIMEOUT', 'ROLLOUT_TIMEOUT', 'API_VERIFY_TIMEOUT', 'REQUEST_TIMEOUT',
    'TENANT_NAMESPACE',
)


def say(message):
    line = f'[{datetime.datetime.now().astimezone().isoformat(timespec="seconds")}] {message}'
    with LOG_LOCK:
        print(line, flush=True)
        if LOG:
            with LOG.open('a', encoding='utf-8') as stream:
                stream.write(line + '\n')


def write_json(name, value):
    path = WORK / name
    temporary = path.with_name(path.name + '.tmp')
    temporary.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    temporary.chmod(0o600)
    temporary.replace(path)
    return path


def checkpoint():
    STATE['step'] = STEP
    write_json('state.json', STATE)


def step(number, title):
    global STEP
    STEP = f'{number}/9 {title}'
    say(f'========== {STEP} ==========')
    checkpoint()


def run(args, *, input_text=None, timeout=None, show=True):
    if timeout is None:
        timeout = int(E.get('REQUEST_TIMEOUT', '60')) + 15
    result = subprocess.run(args, input=input_text, text=True, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=timeout)
    if result.returncode:
        # 不打印完整命令；Secret/令牌不会进入错误命令字符串。
        detail = result.stderr.strip() or result.stdout.strip() or '无错误输出'
        if 'secret' in args:
            # API 校验错误可能回显整个 patch；禁止把运行配置写进普通日志。
            categories = [word for word in ['Conflict','Forbidden','Unauthorized','NotFound',
                          'Invalid','test failed','timeout','connection refused']
                          if word.lower() in detail.lower()]
            detail = 'Secret 读取/更新失败：' + (', '.join(categories) or '请核对配置、权限和连接')
        raise RuntimeError(f'命令退出码 {result.returncode}：{detail}')
    if show and result.stdout.strip():
        say(result.stdout.strip())
    return result.stdout


def output_reader(stream, label, captured=None, last_output=None):
    try:
        for line in stream:
            if captured is not None:
                captured.append(line)
            message = line.rstrip('\r\n')
            if message:
                if TOKEN:
                    message = message.replace(TOKEN, '[已隐藏令牌]')
                say(f'[{label}] {message}')
                if last_output is not None:
                    last_output[0] = time.monotonic()
    finally:
        stream.close()


def stop_output(process, readers):
    if process.poll() is None:
        try:
            os.killpg(process.pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        try:
            process.wait(timeout=3)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(process.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            process.wait()
    for reader in readers:
        reader.join(timeout=3)


def run_live(args, *, label, timeout):
    # 仅用于摘要、rollout等公开输出；Secret读取仍走原run()，不转发内容。
    started = time.monotonic()
    last_output = [started]
    output, errors = [], []
    say(f'{label}开始')
    process = subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                               text=True, encoding='utf-8', errors='replace',
                               start_new_session=True)
    readers = [threading.Thread(target=output_reader, args=(stream, label, captured, last_output), daemon=True)
               for stream, captured in ((process.stdout, output), (process.stderr, errors))]
    for reader in readers:
        reader.start()
    try:
        while True:
            remaining = started + timeout - time.monotonic()
            if remaining <= 0:
                raise TimeoutError(f'{label}超时（{timeout}秒）')
            try:
                code = process.wait(timeout=min(10, remaining))
                break
            except subprocess.TimeoutExpired:
                now = time.monotonic()
                if now - last_output[0] >= 10:
                    say(f'{label}进行中，已用 {int(now - started)} 秒')
                    last_output[0] = now
    finally:
        stop_output(process, readers)
    if code:
        raise RuntimeError(f'命令退出码 {code}：{"".join(errors).strip() or "".join(output).strip()}')
    say(f'{label}完成，用时 {time.monotonic() - started:.1f} 秒')
    return ''.join(output)


class PodLogTail:
    def __init__(self):
        self.process = None
        self.readers = []
        self.target = None

    def start(self, pod, container, label):
        if self.target == pod:
            return
        self.close()
        self.target = pod
        try:
            self.process = subprocess.Popen(
                K + ['-n', NS, 'logs', pod, '-c', container, '--follow', '--timestamps', '--tail=20'],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                encoding='utf-8', errors='replace', start_new_session=True)
        except OSError as exc:
            say(f'{label}暂不可用：{exc}')
            return
        self.readers = [threading.Thread(target=output_reader, args=(stream, label), daemon=True)
                        for stream in (self.process.stdout, self.process.stderr)]
        for reader in self.readers:
            reader.start()

    def close(self):
        if self.process is not None:
            stop_output(self.process, self.readers)
            self.process, self.readers = None, []


def k(*args, show=True, timeout=None, live=False, label=None):
    # exec 计算大文件 SHA、rollout watch 可能超过普通单请求超时。
    override = ['--request-timeout=' + str(timeout) + 's'] if timeout else []
    if live:
        return run_live(K + override + list(args), label=label or STEP,
                        timeout=timeout or int(E['REQUEST_TIMEOUT']) + 15)
    return run(K + override + list(args), show=show, timeout=timeout)


def obj(kind, name, namespace=None, missing_ok=False):
    args = (['-n', namespace] if namespace else []) + ['get', kind, name, '-o', 'json']
    if missing_ok:
        args.append('--ignore-not-found')
    raw = k(*args, show=False)
    return json.loads(raw) if raw.strip() else None


def create(name, document):
    # 复用当前任务已创建的对象；不覆盖既有对象内容。
    write_json(name, document)
    documents = document['items'] if document['kind'] == 'List' else [document]
    for index, item in enumerate(documents):
        metadata = item['metadata']
        kind, object_name, namespace = item['kind'], metadata['name'], metadata.get('namespace')
        key = f'{kind}/{namespace or ""}/{object_name}'
        current = obj(kind, object_name, namespace, missing_ok=True)
        saved = STATE.setdefault('objects', {}).get(key)
        if (MODE == 'resume' and kind == 'Pod' and current is not None
                and current.get('status', {}).get('phase') in {'Failed', 'Succeeded'}
                and (current['status']['phase'] == 'Failed' or object_name == SOURCE_POD)):
            # 显式续跑时重建已退出的临时 Pod；已成功完成的 hash Pod 直接复用。
            if saved and current['metadata']['uid'] != saved['uid']:
                raise ValueError(f'{key} UID 已变化，停止复用')
            delete_record({'kind': kind, 'name': object_name, 'namespace': namespace,
                           'uid': current['metadata']['uid']})
            k('-n', namespace, 'wait', '--for=delete', 'pod/' + object_name,
              '--timeout=60s', timeout=75)
            STATE['objects'].pop(key, None)
            checkpoint()
            current, saved = None, None
        if saved and current is None and kind in {'Pod', 'Service', 'NetworkPolicy'}:
            STATE['objects'].pop(key)
            saved = None
        if current is None:
            if saved:
                raise ValueError(f'{key} 已消失；保留原任务，不使用同名替代对象')
            path = write_json(name + f'.{index}.json', item)
            k('create', '--validate=strict', '-f', str(path))
            current = obj(kind, object_name, namespace)
        if saved and current['metadata']['uid'] != saved['uid']:
            raise ValueError(f'{key} UID 已变化，停止复用')
        STATE['objects'][key] = {'kind': kind, 'name': object_name,
                                 'namespace': namespace, 'uid': current['metadata']['uid']}
        checkpoint()


def quantity(value):
    match = re.fullmatch(r'(\d+)(Ki|Mi|Gi|Ti|Pi|Ei|K|M|G|T|P|E)?', value)
    if not match:
        raise ValueError(f'不能识别容量 {value!r}，请使用整数或 8Gi 一类格式')
    units = {'': 1}
    for index, letter in enumerate('KMGTPE', 1):
        units[letter] = 1000 ** index
        units[letter + 'i'] = 1024 ** index
    return int(match[1]) * units[match[2] or '']


def load_config(secret):
    cfg = json.loads(base64.b64decode(secret['data'][E['VM_CONFIG_KEY']], validate=True))
    service = cfg['Service']
    if not service.get('ClusterID') or not isinstance(service.get('Media'), list):
        raise ValueError('配置必须包含 Service.ClusterID 和 Service.Media 列表')
    if (STATE.get('task_mode') != 'repair' and not media_by_key(cfg, E['MEDIA_KEY'])
            and E['KIND'] == 'INSTALL_ISO' and E['OS_FAMILY'] == 'windows'):
        driver = next((item for item in service['Media']
                       if item['media_key'] == E['DRIVER_KEY']), None)
        if not driver or driver['kind'] != 'DRIVER_ISO':
            raise ValueError('Windows 安装 ISO 需要已登记的 DRIVER_ISO，请先导入驱动 ISO')
    return cfg


def secret_exposes(volume, inside):
    sources = ([volume['secret']] if 'secret' in volume else [])
    sources += [x['secret'] for x in volume.get('projected', {}).get('sources', []) if 'secret' in x]
    for source in sources:
        if source.get('secretName', source.get('name')) != E['RUNTIME_SECRET']:
            continue
        paths = {x['key']: x['path'] for x in source.get('items', [])}
        if 'items' in source and E['VM_CONFIG_KEY'] not in paths:
            continue
        if inside == paths.get(E['VM_CONFIG_KEY'], E['VM_CONFIG_KEY']):
            return True
    return False


def init_copies_config(spec, volumes, destination_name, inside):
    # 复制行为已由用户提供的初始化命令确认；只核对卷引用，不逐字审查 Shell。
    if inside != E['VM_CONFIG_KEY']:
        return False
    for init in spec.get('initContainers', []):
        mounts = init.get('volumeMounts', [])
        if not any(m['name'] == destination_name for m in mounts):
            continue
        if any(secret_exposes(volumes.get(m['name'], {}), inside) for m in mounts):
            return True
    return False


def check_config_mount(deploy):
    # 核对 ANI_VM_CONFIG_FILE 到 Secret key 的直接挂载或已确认的初始化复制链路。
    # envFrom/valueFrom/subPathExpr 等无法静态确定的形式停止，不猜测实际配置源。
    spec = deploy['spec']['template']['spec']
    volumes = {item['name']: item for item in spec.get('volumes', [])}
    matches = []
    for container in spec['containers']:
        for item in container.get('env', []):
            if item['name'] != 'ANI_VM_CONFIG_FILE' or not item.get('value'):
                continue
            target = PurePosixPath(item['value'])
            if not target.is_absolute():
                continue
            mounts = sorted(container.get('volumeMounts', []),
                            key=lambda m: len(m['mountPath']), reverse=True)
            for mount in mounts:
                try:
                    relative = target.relative_to(PurePosixPath(mount['mountPath']))
                except ValueError:
                    continue
                if mount.get('subPathExpr'):
                    break
                inside = str(PurePosixPath(mount.get('subPath', '')) / relative)
                volume = volumes.get(mount['name'], {})
                if secret_exposes(volume, inside):
                    matches.append(container['name'] + '（直接挂载）')
                elif ('emptyDir' in volume
                      and init_copies_config(spec, volumes, mount['name'], inside)):
                    matches.append(container['name'] + '（Secret → 初始化复制 → 内存卷）')
                break  # 更深的挂载会遮蔽父挂载。
    if not matches:
        raise ValueError('无法确认 ANI_VM_CONFIG_FILE 实际来自指定 Secret/key。'
                         '请检查参数；此脚本不自动切换 ConfigMap 或其他部署方式')
    say('已核对运行配置挂载，容器：' + ', '.join(matches))


def api_items():
    url = E['GOV_API'].rstrip('/') + '/api/v1/virtual-machine-media'
    request = urllib.request.Request(url, headers={'Authorization': 'Bearer ' + TOKEN})
    context = ssl.create_default_context(cafile=E['API_CA_FILE'] or None)
    # 禁止带凭据跨地址重定向；入口必须填写最终 API 地址。
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            return None
    opener = urllib.request.build_opener(NoRedirect(), urllib.request.HTTPSHandler(context=context))
    try:
        with opener.open(request, timeout=20) as response:
            data = json.load(response)
    except urllib.error.HTTPError as exc:
        raise RuntimeError(f'租户 API 返回 HTTP {exc.code}，请检查入口、令牌及权限') from None
    items = data.get('items')
    if not isinstance(items, list):
        raise ValueError('租户 API 响应缺少 items 列表，请确认入口指向正确接口')
    return items


def wait_resource(kind, name, timeout, ready=False):
    with closing(PodLogTail()) as logs:
        return wait_resource_status(kind, name, timeout, ready, logs)


def wait_resource_status(kind, name, timeout, ready, logs):
    started = time.monotonic()
    deadline = time.monotonic() + timeout
    previous = None
    last_print = 0
    log_warning = False
    while True:
        current = obj(kind, name, NS)
        status = current.get('status', {})
        phase = status.get('phase', 'Pending')
        conditions = status.get('conditions', [])
        if kind == 'dv' and phase == 'ImportInProgress' and logs.target is None:
            try:
                raw = k('-n', NS, 'get', 'pvc', name, '--ignore-not-found', '-o', 'json',
                        show=False, timeout=5)
                pvc = json.loads(raw) if raw.strip() else {}
                importer = pvc.get('metadata', {}).get('annotations', {}).get(
                    'cdi.kubevirt.io/storage.import.importPodName')
                if importer:
                    logs.start(importer, 'importer', 'CDI导入日志')
            except (RuntimeError, ValueError, subprocess.TimeoutExpired) as exc:
                # 日志显示失败不改变导入结果；继续读取原DataVolume状态。
                if not log_warning:
                    say(f'CDI日志暂不可用，继续显示导入状态：{exc}')
                    log_warning = True
        elif kind == 'pod' and name == HASH_POD and phase == 'Running':
            logs.start(name, 'hash', '目标盘摘要日志')
        if phase == 'Failed':
            message = status.get('message') or '; '.join(c.get('message', '') for c in conditions)
            raise RuntimeError(f'{kind}/{name} 已 Failed：{message or "查看对应Pod日志"}')
        if kind == 'pod':
            for item in status.get('initContainerStatuses', []) + status.get('containerStatuses', []):
                state = item.get('state', {})
                waiting = state.get('waiting', {})
                if waiting.get('reason') in {
                    'ImagePullBackOff', 'ErrImagePull', 'InvalidImageName',
                    'CreateContainerConfigError', 'CreateContainerError', 'CrashLoopBackOff',
                    'RunContainerError',
                }:
                    raise RuntimeError(f'pod/{name}：{waiting.get("reason")}；{waiting.get("message", "")}')
                ended = state.get('terminated', {})
                if ended.get('exitCode', 0):
                    raise RuntimeError(f'pod/{name} 容器退出码 {ended["exitCode"]}，可直接查看该 Pod 日志')
        if ready:
            if any(c['type'] == 'Ready' and c['status'] == 'True' for c in conditions):
                say(f'{kind}/{name} Ready')
                return current
            if phase == 'Succeeded':
                raise RuntimeError(f'{kind}/{name} 已退出，不能继续提供 HTTP 文件服务')
        elif phase == 'Succeeded':
            say(f'{kind}/{name} Succeeded')
            return current
        progress = status.get('progress')
        summary = phase + (f' 进度={progress}' if progress else '') + ' ' + '; '.join(
            f'{c.get("type")}={c.get("status")} {c.get("reason", "")} {c.get("message", "")}'.strip()
            for c in conditions)
        now = time.monotonic()
        if summary != previous or now - last_print >= 10:
            say(f'等待 {kind}/{name}：{summary.strip()}；已用 {int(now - started)} 秒')
            previous, last_print = summary, now
        if now >= deadline:
            raise TimeoutError(f'{kind}/{name} 等待超时（{timeout} 秒）')
        time.sleep(min(5, max(0, deadline - now)))


def media_by_key(cfg, key):
    return next((item for item in cfg['Service']['Media'] if item['media_key'] == key), None)


def grant_media_read(cfg, entry, deployment):
    # 读取实际 Deployment 身份，授予介质读取及 CDI 跨 namespace 克隆权限。
    service_account = deployment['spec']['template']['spec'].get('serviceAccountName') or 'default'
    sources = [entry]
    driver_key = entry.get('driver_media_key', '')
    if driver_key:
        driver = media_by_key(cfg, driver_key)
        if driver is None:
            raise ValueError(f'关联驱动 {driver_key} 尚未登记')
        sources.append(driver)
    deployment_meta = deployment['metadata']
    annotations = deployment_meta.get('annotations', {})
    ownership = {key: annotations[key] for key in
                 ('meta.helm.sh/release-name', 'meta.helm.sh/release-namespace') if key in annotations}
    labels = {}
    if len(ownership) == 2:
        labels['app.kubernetes.io/managed-by'] = 'Helm'
    role_name = E['RESOURCE_DEPLOY'] + '-media-reader'
    items = []
    namespaces = sorted({item['namespace'] for item in sources})
    for namespace in namespaces:
        metadata = {'name': role_name, 'namespace': namespace,
                    'labels': labels, 'annotations': ownership}
        items.extend([
            {'apiVersion': 'rbac.authorization.k8s.io/v1', 'kind': 'Role', 'metadata': metadata,
             'rules': [{'apiGroups': [''], 'resources': ['persistentvolumeclaims'], 'verbs': ['get']},
                       {'apiGroups': ['cdi.kubevirt.io'], 'resources': ['datavolumes/source'],
                        'verbs': ['create']}]},
            {'apiVersion': 'rbac.authorization.k8s.io/v1', 'kind': 'RoleBinding', 'metadata': metadata,
             'roleRef': {'apiGroup': 'rbac.authorization.k8s.io', 'kind': 'Role', 'name': role_name},
             'subjects': [{'kind': 'ServiceAccount', 'name': service_account,
                           'namespace': E['RESOURCE_NS']}]},
        ])
    path = write_json('media-reader-rbac.json', {'apiVersion': 'v1', 'kind': 'List', 'items': items})
    k('apply', '-f', str(path))
    say(f'Resource 身份：{E["RESOURCE_NS"]}/{service_account}；介质读取和 CDI 克隆授权：' + ', '.join(namespaces))
    STATE['rbac_completed'] = True
    checkpoint()


def export_catalog(cfg):
    media = cfg['Service']['Media']
    path = write_json('media-catalog.json', media)
    say(f'已登记的介质目录记录：{path}')
    say('介质已写入 Resource 运行配置，无需回填 Installer Config 或重跑安装步骤。')


def delete_record(record):
    plurals = {'Pod': 'pods', 'Service': 'services', 'NetworkPolicy': 'networkpolicies'}
    kind = record['kind']
    api = 'apis/networking.k8s.io/v1' if kind == 'NetworkPolicy' else 'api/v1'
    url = f'/{api}/namespaces/{record["namespace"]}/{plurals[kind]}/{record["name"]}'
    options = {'apiVersion': 'v1', 'kind': 'DeleteOptions', 'preconditions': {'uid': record['uid']}}
    result = subprocess.run(K + ['delete', '--raw', url, '-f', '-'],
                            input=json.dumps(options), text=True, capture_output=True,
                            timeout=int(E['REQUEST_TIMEOUT']) + 15)
    if result.returncode and '(NotFound)' not in result.stderr:
        raise RuntimeError(f'临时对象删除失败 {kind}/{record["name"]}：{result.stderr.strip()}')


def cleanup_temporary():
    # 只删除本任务记录的临时对象，不删除源盘、namespace、RBAC 或配置备份。
    records = list(STATE.get('objects', {}).items())
    for key, record in records:
        if record['kind'] not in {'Pod', 'Service', 'NetworkPolicy'}:
            continue
        delete_record(record)
        STATE['objects'].pop(key, None)
        checkpoint()
        say('已提交删除或已不存在：' + key)
    STATE['cleanup_completed'] = True
    checkpoint()


def restart_resource():
    if STATE.get('rollout_completed'):
        say('本任务已完成 Resource 配置刷新，续跑不重复重启。')
        return
    step(8, '刷新 Resource 配置')
    if not STATE.get('rollout_requested'):
        STATE['rollout_requested'] = True
        checkpoint()
        k('-n', E['RESOURCE_NS'], 'rollout', 'restart', 'deployment/' + E['RESOURCE_DEPLOY'])
    else:
        # 上次 restart 可能已经提交，先查看原生重启注解，避免重复滚动。
        deployment = obj('deployment', E['RESOURCE_DEPLOY'], E['RESOURCE_NS'])
        restarted_at = deployment['spec']['template'].get('metadata', {}).get('annotations', {}).get(
            'kubectl.kubernetes.io/restartedAt')
        if restarted_at == STATE.get('restart_annotation_before'):
            k('-n', E['RESOURCE_NS'], 'rollout', 'restart', 'deployment/' + E['RESOURCE_DEPLOY'])
    k('-n', E['RESOURCE_NS'], 'rollout', 'status', 'deployment/' + E['RESOURCE_DEPLOY'],
      '--timeout=' + E['ROLLOUT_TIMEOUT'] + 's', timeout=int(E['ROLLOUT_TIMEOUT']) + 15,
      live=True, label='Resource滚动更新')
    STATE['rollout_completed'] = True
    checkpoint()


def prepare_api():
    global TOKEN
    if E['VERIFY_API'] != 'true':
        return
    parsed = urllib.parse.urlparse(E['GOV_API'])
    if parsed.scheme not in {'http', 'https'} or not parsed.netloc or parsed.username or parsed.password:
        raise ValueError('VERIFY_API=true 时请填写最终 GOV_API 地址')
    TOKEN = E.get('ANI_TOKEN', '') or getpass.getpass('租户令牌（不含 Bearer，输入不回显）：')
    if not TOKEN or any(character.isspace() for character in TOKEN):
        raise ValueError('令牌为空或包含空白')


def finish(cfg):
    export_catalog(cfg)
    if STATE['task_mode'] == 'repair':
        say('本次只补介质读取、CDI 克隆授权并保存目录记录，未改 Secret，无需重启 Resource。')
    else:
        restart_resource()
    if E.get('VM_GRANT_ACCESS_SCRIPT'):
        run_live(['bash', E['VM_GRANT_ACCESS_SCRIPT']], timeout=int(E['ROLLOUT_TIMEOUT']),
                 label='租户VM权限配置')
    step(9, '完成登记并清理临时资源')
    cleanup_temporary()
    if E['VERIFY_API'] == 'true':
        deadline = time.monotonic() + int(E['API_VERIFY_TIMEOUT'])
        while True:
            matches = [item for item in api_items()
                       if item.get('mediaKey', item.get('media_key')) == E['MEDIA_KEY']]
            if matches:
                write_json('api-media.json', matches)
                STATE['api_verified'] = True
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('租户 API 尚未返回本次介质；目录和源盘已保留，可从原任务续跑')
            time.sleep(5)
    else:
        say('VERIFY_API=false：跳过业务 API 查询，不创建测试 VM。')
    STATE.pop('error', None)
    STATE['failed'] = False
    STATE['completed'] = True
    checkpoint()
    say(f'完成：{E["MEDIA_KEY"]}；源盘 {NS}/{PVC} 保留。')
    say(f'任务目录：{WORK}')


def image_virtual_bytes(source_bytes):
    if E['KIND'] != 'DISK_IMAGE':
        return source_bytes
    header = base64.b64decode(k('-n', NS, 'exec', SOURCE_POD, '--', 'sh', '-ec',
                               'head -c 72 /media/image | base64', show=False))
    if header[:4] != b'QFI\xfb':
        STATE['input_format'] = 'raw'
        return source_bytes
    if len(header) < 32:
        raise ValueError('qcow2 文件头不完整')
    STATE['input_format'] = 'qcow2'
    virtual_bytes = struct.unpack('>Q', header[24:32])[0]
    if virtual_bytes <= 0:
        raise ValueError('qcow2 虚拟容量无效')
    return virtual_bytes


def main():
    global WORK, LOG, K, NS, PVC, SOURCE_POD, HASH_POD, STATE, MODE
    if sys.version_info < (3, 8):
        raise ValueError('需要 Python 3.8 或更高版本')
    args = sys.argv[1:]
    if args == ['--help']:
        print('新导入：bash vm-image-import-fixed.sh\n'
              '续跑：bash vm-image-import-fixed.sh --resume <任务目录>\n'
              '修复已登记介质：bash vm-image-import-fixed.sh --repair-existing [media_key]\n'
              '清理临时对象：bash vm-image-import-fixed.sh --cleanup <任务目录>')
        return
    if len(args) == 2 and args[0] in {'--resume', '--cleanup'}:
        MODE = 'resume' if args[0] == '--resume' else 'cleanup'
        WORK = Path(args[1]).expanduser().resolve()
        STATE = json.loads((WORK / 'state.json').read_text(encoding='utf-8'))
        if not STATE.get('parameters'):
            raise ValueError('这是旧脚本任务目录。已登记介质请用 --repair-existing，不直接重跑旧导入。')
        E.update(STATE['parameters'])
    elif args and args[0] == '--repair-existing' and len(args) <= 2:
        MODE = 'repair'
        if len(args) == 2:
            E['MEDIA_KEY'] = args[1]
    elif args:
        raise ValueError('参数用法见 bash vm-image-import-fixed.sh --help')
    STATE.setdefault('task_mode', 'repair' if MODE == 'repair' else 'import')
    if WORK is None:
        root = Path(E['WORK_ROOT']).expanduser().resolve()
        root.mkdir(parents=True, exist_ok=True, mode=0o700)
        WORK = Path(tempfile.mkdtemp(prefix='import-', dir=root))
    LOG = WORK / 'import.log'
    STATE['script_path'] = str(Path(E['VM_IMPORT_SCRIPT']).resolve())
    say(f'任务目录：{WORK}；模式：{MODE}')
    if not shutil.which('kubectl'):
        raise ValueError('管理机缺少 kubectl')
    config_file = Path(E['KUBE_CONFIG_FILE']).expanduser().resolve()
    K = ['kubectl', '--kubeconfig', str(config_file), '--request-timeout=' + E['REQUEST_TIMEOUT'] + 's']
    if not E['KUBE_CONTEXT']:
        E['KUBE_CONTEXT'] = k('config', 'current-context', show=False).strip()
    K.extend(['--context', E['KUBE_CONTEXT']])
    STATE['parameters'] = {key: E[key] for key in PARAMETERS}
    STATE['kubectl'] = K
    NS = STATE.get('namespace') or E['MEDIA_NS'] or (
        'vm-media-' + datetime.datetime.now().strftime('%Y%m%d%H%M%S') + '-' + str(os.getpid()))
    PVC = STATE.get('pvc') or E['PVC']
    SOURCE_POD, HASH_POD = PVC + '-http', PVC + '-hash'
    STATE.update(namespace=NS, pvc=PVC, media_key=E['MEDIA_KEY'])
    checkpoint()
    if MODE == 'cleanup':
        cleanup_temporary()
        say('临时对象删除请求已提交；源盘、namespace、授权和备份均保留。')
        return

    step(1, '读取导入参数')
    for name in ['POD_READY_TIMEOUT', 'IMPORT_TIMEOUT', 'HASH_TIMEOUT', 'ROLLOUT_TIMEOUT',
                 'API_VERIFY_TIMEOUT', 'REQUEST_TIMEOUT']:
        if not E[name].isdigit() or int(E[name]) < 1:
            raise ValueError(f'{name} 必须是正整数秒数')
    if STATE['task_mode'] != 'repair':
        if E['KIND'] not in {'DISK_IMAGE', 'INSTALL_ISO', 'DRIVER_ISO'}:
            raise ValueError('KIND 必须是 DISK_IMAGE、INSTALL_ISO 或 DRIVER_ISO')
        if E['OS_FAMILY'] not in {'linux', 'windows'} or E['FIRMWARE'] not in {'bios', 'uefi'}:
            raise ValueError('OS_FAMILY/FIRMWARE 填写错误')
        if not PurePosixPath(E['SRC_FILE']).is_absolute() or quantity(E['SIZE']) <= 0:
            raise ValueError('请填写 SRC_FILE 绝对路径和正数 SIZE')
        if not re.fullmatch(r'[a-z0-9](?:[-a-z0-9]*[a-z0-9])?', NS) or len(NS) > 63:
            raise ValueError('MEDIA_NS 命名无效')
        if not re.fullmatch(r'[a-z0-9](?:[-a-z0-9]*[a-z0-9])?', PVC) or len(PVC) > 58:
            raise ValueError('PVC 请使用不超过58字符的小写字母、数字和连字符')
    if E['VERIFY_API'] not in {'true', 'false'}:
        raise ValueError('VERIFY_API 必须是 true 或 false')

    step(2, '读取 Resource 配置')
    deployment = obj('deployment', E['RESOURCE_DEPLOY'], E['RESOURCE_NS'])
    check_config_mount(deployment)
    write_json('deployment.json', deployment)
    secret = obj('secret', E['RUNTIME_SECRET'], E['RESOURCE_NS'])
    cfg = load_config(secret)
    secret_uid = secret['metadata']['uid']
    cluster_id = cfg['Service']['ClusterID']
    if STATE.get('secret_uid', secret_uid) != secret_uid:
        raise ValueError('运行配置 Secret UID 已变化，保留原任务')
    if STATE.get('cluster_id', cluster_id) != cluster_id:
        raise ValueError('Service.ClusterID 已变化，保留原任务')
    STATE.update(secret_uid=secret_uid, cluster_id=cluster_id)
    if 'restart_annotation_before' not in STATE:
        STATE['restart_annotation_before'] = deployment['spec']['template'].get('metadata', {}).get(
            'annotations', {}).get('kubectl.kubernetes.io/restartedAt')
    if not (WORK / 'runtime-secret.original.json').exists():
        write_json('runtime-secret.original.json', secret)
    checkpoint()
    prepare_api()
    existing = media_by_key(cfg, E['MEDIA_KEY'])
    if STATE['task_mode'] == 'repair':
        if existing is None:
            raise ValueError(f'目录中没有 {E["MEDIA_KEY"]}，请使用新导入模式')
        NS, PVC = existing['namespace'], existing['pvc_name']
        STATE.update(namespace=NS, pvc=PVC, pvc_uid=existing['pvc_uid'])
        say(f'保留已登记条目，不重新导入：{NS}/{PVC}')
        step(7, '补齐介质与关联驱动的读取和克隆授权')
        grant_media_read(cfg, existing, deployment)
        finish(cfg)
        return
    if existing is not None:
        own = (MODE == 'resume' and existing['namespace'] == NS and existing['pvc_name'] == PVC
               and existing['pvc_uid'] == STATE.get('pvc_uid')
               and existing['checksum'] == STATE.get('target_sha256'))
        if not own:
            raise ValueError('MEDIA_KEY 已登记，不覆盖。修复授权请运行 --repair-existing ' + E['MEDIA_KEY'])
        say('本任务介质已写入 Secret，继续授权、导出和发布，不重复导入。')
        STATE['secret_updated'] = True
        grant_media_read(cfg, existing, deployment)
        finish(cfg)
        return
    if MODE == 'import' and obj('namespace', NS, missing_ok=True):
        raise ValueError(f'{NS} 已存在；请从原任务 --resume，不新建重复源盘')

    mode = 'Block' if E['KIND'] == 'DISK_IMAGE' else 'Filesystem'
    STATE['volume_mode'] = mode
    security = {'allowPrivilegeEscalation': False, 'readOnlyRootFilesystem': True,
                'capabilities': {'drop': ['ALL']}}
    resources = {'requests': {'cpu': '100m', 'memory': '64Mi'},
                 'limits': {'cpu': '1', 'memory': '128Mi'}}
    pod_security = {'runAsUser': 107, 'runAsGroup': 107, 'runAsNonRoot': True,
                    'seccompProfile': {'type': 'RuntimeDefault'}}
    if not STATE.get('content_verified'):
        if not STATE.get('import_completed'):
            step(3, '准备源文件 HTTP 服务')
            create('namespace.json', {'apiVersion': 'v1', 'kind': 'Namespace',
                                      'metadata': {'name': NS}})
            STATE['namespace_created'] = True
            checkpoint()
            http = {'apiVersion': 'v1', 'kind': 'Pod',
                    'metadata': {'name': SOURCE_POD, 'namespace': NS, 'labels': {'app': SOURCE_POD}},
                    'spec': {'nodeName': E['SRC_NODE'], 'restartPolicy': 'Never',
                             'automountServiceAccountToken': False, 'securityContext': pod_security,
                             'containers': [{'name': 'http', 'image': E['TOOL_IMAGE'],
                                             'command': ['sh', '-ec', 'test -r /media/image; exec httpd -f -p 8080 -h /media'],
                                             'readinessProbe': {'tcpSocket': {'port': 8080}, 'periodSeconds': 3},
                                             'resources': resources, 'securityContext': security,
                                             'volumeMounts': [{'name': 'input', 'mountPath': '/media/image', 'readOnly': True}]}],
                             'volumes': [{'name': 'input', 'hostPath': {'path': E['SRC_FILE'], 'type': 'File'}}]}}
            service = {'apiVersion': 'v1', 'kind': 'Service',
                       'metadata': {'name': SOURCE_POD, 'namespace': NS},
                       'spec': {'selector': {'app': SOURCE_POD}, 'ports': [{'port': 8080, 'targetPort': 8080}]}}
            policy = {'apiVersion': 'networking.k8s.io/v1', 'kind': 'NetworkPolicy',
                      'metadata': {'name': SOURCE_POD, 'namespace': NS},
                      'spec': {'podSelector': {'matchLabels': {'app': SOURCE_POD}}, 'policyTypes': ['Ingress'],
                               'ingress': [{'from': [{'podSelector': {}}], 'ports': [{'protocol': 'TCP', 'port': 8080}]}]}}
            create('http.json', {'apiVersion': 'v1', 'kind': 'List', 'items': [http, service, policy]})
            wait_resource('pod', SOURCE_POD, int(E['POD_READY_TIMEOUT']), ready=True)

            step(4, '读取文件容量和内容摘要')
            if not STATE.get('source_sha256'):
                source_bytes = int(k('-n', NS, 'exec', SOURCE_POD, '--', 'stat', '-c', '%s',
                                     '/media/image', show=False).strip())
                virtual_bytes = image_virtual_bytes(source_bytes)
                if source_bytes <= 0 or virtual_bytes > quantity(E['SIZE']):
                    raise ValueError(f'SIZE 不足：文件 {source_bytes} 字节，所需容量 {virtual_bytes} 字节')
                say(f'源文件 {source_bytes} 字节（{source_bytes / 1024 ** 3:.2f} GiB），开始计算内容摘要')
                source_sha = k('-n', NS, 'exec', SOURCE_POD, '--', 'sha256sum', '/media/image',
                               show=False, timeout=int(E['HASH_TIMEOUT']),
                               live=True, label='源文件SHA256').split()[0]
                if not re.fullmatch(r'[0-9a-f]{64}', source_sha):
                    raise ValueError('原始文件 SHA256 无效')
                STATE.update(source_bytes=source_bytes, image_virtual_bytes=virtual_bytes,
                             source_sha256=source_sha)
                checkpoint()
            source_sha = STATE['source_sha256']
            ip = obj('service', SOURCE_POD, NS)['spec']['clusterIP']
            host = '[' + ip + ']' if ':' in ip else ip
            say(f'文件 {STATE["source_bytes"]} 字节；虚拟/介质容量 {STATE["image_virtual_bytes"]} 字节')

            step(5, '导入 DataVolume')
            dv = {'apiVersion': 'cdi.kubevirt.io/v1beta1', 'kind': 'DataVolume',
                  'metadata': {'name': PVC, 'namespace': NS},
                  'spec': {'source': {'http': {'url': f'http://{host}:8080/image',
                                               'checksum': 'sha256:' + source_sha}}, 'contentType': 'kubevirt',
                           'storage': {'storageClassName': E['STORAGE_CLASS'], 'volumeMode': mode,
                                       'accessModes': ['ReadWriteOnce'],
                                       'resources': {'requests': {'storage': E['SIZE']}}}}}
            create('datavolume.json', dv)
            wait_resource('dv', PVC, int(E['IMPORT_TIMEOUT']))
            STATE['import_completed'] = True
            checkpoint()

        source = obj('pvc', PVC, NS)
        if source.get('status', {}).get('phase') != 'Bound' or source['spec'].get('volumeMode', 'Filesystem') != mode:
            raise ValueError('导入后的源 PVC 未 Bound 或卷模式不同')
        if STATE.get('pvc_uid', source['metadata']['uid']) != source['metadata']['uid']:
            raise ValueError('源 PVC UID 已变化，保留原任务')
        STATE['pvc_uid'] = source['metadata']['uid']
        checkpoint()

        step(6, '记录源 PVC 内容摘要')
        if mode == 'Block':
            code = 'set -eu; set -o pipefail; sha256sum /dev/source | awk \'{print "sha256="$1}\''
        else:
            code = f'''set -eu
set -o pipefail
mkfifo /work/p
(head -c {STATE['source_bytes']} | sha256sum > /work/prefix; cat >/dev/null) </work/p &
pid=$!
tee /work/p </source/disk.img | sha256sum >/work/full
wait "$pid"
[ "$(cut -d' ' -f1 /work/prefix)" = {STATE['source_sha256']} ]
printf 'sha256=%s\\nbytes=%s\\n' "$(cut -d' ' -f1 /work/full)" "$(stat -c %s /source/disk.img)"
'''
        container = {'name': 'hash', 'image': E['TOOL_IMAGE'], 'command': ['sh', '-ec', code],
                     'resources': resources, 'securityContext': security,
                     'volumeMounts': [{'name': 'work', 'mountPath': '/work'}]}
        if mode == 'Block':
            container['volumeDevices'] = [{'name': 'source', 'devicePath': '/dev/source'}]
        else:
            container['volumeMounts'].append({'name': 'source', 'mountPath': '/source', 'readOnly': True})
        hp = {'apiVersion': 'v1', 'kind': 'Pod', 'metadata': {'name': HASH_POD, 'namespace': NS},
              'spec': {'restartPolicy': 'Never', 'automountServiceAccountToken': False,
                       'securityContext': dict(pod_security, fsGroup=107), 'containers': [container],
                       'volumes': [{'name': 'source', 'persistentVolumeClaim': {'claimName': PVC, 'readOnly': True}},
                                   {'name': 'work', 'emptyDir': {'sizeLimit': '1Mi'}}]}}
        create('hash-pod.json', hp)
        wait_resource('pod', HASH_POD, int(E['HASH_TIMEOUT']))
        hash_output = k('-n', NS, 'logs', HASH_POD, show=False)
        (WORK / 'media-hash.txt').write_text(hash_output, encoding='utf-8')
        rows = dict(line.split('=', 1) for line in hash_output.splitlines() if '=' in line)
        target_sha = rows.get('sha256', '')
        if not re.fullmatch(r'[0-9a-f]{64}', target_sha):
            raise ValueError('目标内容 SHA256 无效')
        k('-n', NS, 'annotate', 'pvc', PVC, '--overwrite',
          'vm.ani.io/source-sha256=' + target_sha,
          'vm.ani.io/source-input-sha256=' + STATE['source_sha256'])
        capacity = STATE['image_virtual_bytes'] if mode == 'Block' else int(rows['bytes'])
        STATE.update(target_sha256=target_sha, virtual_capacity_bytes=capacity, content_verified=True)
        checkpoint()
    else:
        say('源盘内容摘要已完成，续跑复用结果，不重复全盘计算。')

    step(7, '授权并登记介质')
    source = obj('pvc', PVC, NS)
    if source['metadata']['uid'] != STATE['pvc_uid'] or source.get('status', {}).get('phase') != 'Bound':
        raise ValueError('登记前源 PVC 身份或状态已变化')
    if source['metadata'].get('annotations', {}).get('vm.ani.io/source-sha256') != STATE['target_sha256']:
        raise ValueError('源 PVC 摘要注解已变化')
    write_json('source-pvc.json', source)
    secret = obj('secret', E['RUNTIME_SECRET'], E['RESOURCE_NS'])
    cfg = load_config(secret)
    if secret['metadata']['uid'] != secret_uid or cfg['Service']['ClusterID'] != cluster_id:
        raise ValueError('登记期间运行配置身份已变化')
    entry = {'media_key': E['MEDIA_KEY'], 'name': E['MEDIA_NAME'], 'kind': E['KIND'],
             'cluster_id': cluster_id, 'namespace': NS, 'pvc_name': PVC, 'pvc_uid': STATE['pvc_uid'],
             'checksum': STATE['target_sha256'], 'volume_mode': mode, 'content_type': 'kubevirt',
             'virtual_capacity_bytes': STATE['virtual_capacity_bytes'],
             'requested_bytes': quantity(source['spec']['resources']['requests']['storage']),
             'os_family': E['OS_FAMILY'], 'os_version': E['OS_VERSION'], 'architecture': E['ARCHITECTURE'],
             'firmware': E['FIRMWARE'], 'root_bus': 'virtio', 'data_bus': 'scsi', 'nic_model': 'virtio',
             'persistent_tpm': False, 'persistent_uefi': False, 'driver_media_key': E['DRIVER_KEY'],
             'initialization_capability': 'NONE'}
    write_json('media-entry.json', entry)
    grant_media_read(cfg, entry, deployment)
    existing = media_by_key(cfg, E['MEDIA_KEY'])
    if existing is not None and existing != entry:
        raise ValueError('登记期间 MEDIA_KEY 已被其他条目使用，不覆盖')
    if existing is None:
        if secret.get('immutable'):
            raise ValueError('运行配置 Secret 是 immutable，无法追加介质目录')
        cfg['Service']['Media'].append(entry)
        write_json('runtime-secret.current.json', secret)
        key_path = '/data/' + E['VM_CONFIG_KEY'].replace('~', '~0').replace('/', '~1')
        patch = [{'op': 'test', 'path': '/metadata/uid', 'value': secret_uid},
                 {'op': 'test', 'path': '/metadata/resourceVersion', 'value': secret['metadata']['resourceVersion']},
                 {'op': 'replace', 'path': key_path,
                  'value': base64.b64encode(json.dumps(cfg).encode()).decode()}]
        path = write_json('secret.patch.json', patch)
        STATE['secret_update_attempted'] = True
        checkpoint()
        k('-n', E['RESOURCE_NS'], 'patch', 'secret', E['RUNTIME_SECRET'], '--type=json', '--patch-file', str(path))
    STATE['secret_updated'] = True
    checkpoint()
    finish(cfg)


def interrupted(signum, frame):
    raise KeyboardInterrupt(f'收到信号 {signum}')


signal.signal(signal.SIGTERM, interrupted)
try:
    main()
except BaseException as exc:
    if isinstance(exc, SystemExit) and exc.code == 0:
        raise
    message = str(exc) or type(exc).__name__
    if TOKEN:
        message = message.replace(TOKEN, '[已隐藏令牌]')
    say(f'[失败] 卡在步骤：{STEP}')
    say(f'[原因] {message}')
    if WORK:
        STATE['failed'] = True
        STATE['error'] = message
        checkpoint()
        if STATE.get('secret_update_attempted'):
            say('已尝试更新运行配置；失败不会自动回滚或重发。请先核对 Secret 和发布状态。')
        script = shlex.quote(STATE.get('script_path', 'vm-image-import-fixed.sh'))
        say('从原任务续跑：bash ' + script + ' --resume ' + shlex.quote(str(WORK)))
        say('查看完整日志：' + str(LOG))
    sys.exit(130 if isinstance(exc, KeyboardInterrupt) else 1)
PY
