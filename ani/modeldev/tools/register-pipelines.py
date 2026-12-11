#!/usr/bin/env python3
"""把四条流水线注册到目标 KFP，并打印本次解析到的 profile/ID/version 摘要。

为什么需要：ModelDev 不注册流水线；服务首次 Ensure 会按固定 profile 名称和
IR 版本名从 KFP 解析注册结果并冻结进 environment binding。因此注册结果不再需要
回填 site-values；已有站点保留旧 kfpRegistrations 只是为了保持材料字节。

与仓库里的 deploy/modeldev-environment/publisher.py 的区别：
    后者要求「60 秒内生成、且完全匹配参考集群身份」的 identity receipt，
    换到其它环境必然被拒。本脚本不绑定集群身份，只依赖传入的 endpoint / CA / token。

前置权限（KFP MULTIUSER 模式按 SubjectAccessReview 判定）：
    需要对 ani-system 命名空间的 pipelines / pipeline_versions 具备 list + create。
    注意：modeldev-control 只有按名字 get + list 的权限，没有 create，不够用。

用法：
    # 1) 取出目标环境的 IR（不能直接用仓库原件：换 registry 后哈希会变）
    python3 tools/extract-ir.py /tmp/md-materials.yaml /tmp/md-ir

    # 2) 取令牌（示例，需替换成有 KFP 管理权限的身份）
    kubectl -n <ns> create token <sa> --audience pipelines.kubeflow.org --duration 1h > /tmp/kfp.token

    # 3) 先验证连通性与权限，再注册
    python3 tools/register-pipelines.py --check --endpoint ... --ca-file ... --token-file ...
    python3 tools/register-pipelines.py --ir-dir /tmp/md-ir --endpoint ... --ca-file ... --token-file ...

    # 4) 核对打印出的 profile/ID/version 摘要；新站点无需回填 site-values
"""
import argparse
import hashlib
import json
import os
import sys
import urllib.parse
import uuid

import yaml

from kfpclient import KFPClient

NAMESPACE = "ani-system"
OWNER = "ani-modeldev-service"

PROFILE_IDS = [
    "modeldev-mlp-cpu",
    "modeldev-mlp-gpu",
    "modeldev-sft-lora-cpu",
    "modeldev-sft-lora-gpu",
]

REGISTRATION_KEYS = {
    "modeldev-mlp-cpu": "MODELDEV_MLP_CPU",
    "modeldev-mlp-gpu": "MODELDEV_MLP_GPU",
    "modeldev-sft-lora-cpu": "MODELDEV_SFT_LORA_CPU",
    "modeldev-sft-lora-gpu": "MODELDEV_SFT_LORA_GPU",
}


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def is_uuid(value):
    try:
        return str(uuid.UUID(value)) == value
    except (ValueError, AttributeError, TypeError):
        return False


def parent_description(profile):
    return {
        "schema": "ani.modeldev.managed-pipeline.v1",
        "owner": OWNER,
        "profile_id": profile,
        "namespace": NAMESPACE,
    }


def version_description(profile, digest):
    return {
        "schema": "ani.modeldev.managed-pipeline-version.v1",
        "owner": OWNER,
        "profile_id": profile,
        "ir_sha256": digest,
    }


def describe_parent(profile):
    return canonical(parent_description(profile))


def describe_version(profile, digest):
    return canonical(version_description(profile, digest))


def description_matches(raw, expected):
    try:
        return json.loads(raw or "") == expected
    except (TypeError, ValueError):
        return False


def expected_pipeline_spec(raw_ir):
    docs = [doc for doc in yaml.safe_load_all(raw_ir) if doc]
    if len(docs) == 1:
        return docs[0]
    if len(docs) == 2:
        return {"pipeline_spec": docs[0], "platform_spec": docs[1]}
    raise SystemExit("IR 必须是单文档或 pipeline_spec/platform_spec 两文档")


def find_pipeline(client, profile):
    found = [
        p for p in client.pages("/apis/v2beta1/pipelines", "pipelines", {"namespace": NAMESPACE})
        if p.get("name", p.get("display_name")) == profile and p.get("namespace") == NAMESPACE
    ]
    if len(found) > 1:
        raise SystemExit(f"命名空间 {NAMESPACE} 中存在多个同名 pipeline：{profile}")
    return found[0] if found else None


def ensure_pipeline(client, profile):
    existing = find_pipeline(client, profile)
    if existing:
        if not description_matches(existing.get("description"), parent_description(profile)):
            raise SystemExit(f"pipeline {profile} 已存在，但 description 不是本服务管理的注册，拒绝复用")
        return existing["pipeline_id"], False
    body = canonical({
        "name": profile,
        "display_name": profile,
        "namespace": NAMESPACE,
        "description": describe_parent(profile),
    }).encode()
    client.call("POST", "/apis/v2beta1/pipelines", body)
    created = find_pipeline(client, profile)
    if not created or not is_uuid(created.get("pipeline_id")):
        raise SystemExit(f"创建 pipeline 后无法读回有效 ID：{profile}")
    return created["pipeline_id"], True


def ensure_version(client, profile, pipeline_id, raw_ir):
    digest = hashlib.sha256(raw_ir).hexdigest()
    version_name = "ir-" + digest[:16]
    description = describe_version(profile, digest)
    path = f"/apis/v2beta1/pipelines/{pipeline_id}/versions"

    versions = [v for v in client.pages(path, "pipeline_versions", {})
                if v.get("name", v.get("display_name")) == version_name]
    if len(versions) > 1:
        raise SystemExit(f"pipeline {profile} 下存在多个同名版本：{version_name}")
    if versions:
        if not description_matches(versions[0].get("description"), version_description(profile, digest)):
            raise SystemExit(f"pipeline {profile} 的版本 {version_name} 已存在，但 description 与本地 IR 不符，拒绝复用")
        return versions[0]["pipeline_version_id"], version_name, digest, False

    boundary = "ani-modeldev-" + digest
    body = (
        f"--{boundary}\r\n"
        'Content-Disposition: form-data; name="uploadfile"; filename="pipeline.yaml"\r\n'
        "Content-Type: application/yaml\r\n\r\n"
    ).encode() + raw_ir + f"\r\n--{boundary}--\r\n".encode()
    query = urllib.parse.urlencode({
        "pipelineid": pipeline_id,
        "name": version_name,
        "display_name": version_name,
        "description": description,
    })
    client.call("POST", "/apis/v2beta1/pipelines/upload_version?" + query, body,
                f"multipart/form-data; boundary={boundary}")

    created = [v for v in client.pages(path, "pipeline_versions", {})
               if v.get("name", v.get("display_name")) == version_name]
    if len(created) != 1:
        raise SystemExit(f"上传后无法唯一读回版本：{profile} / {version_name}")
    return created[0]["pipeline_version_id"], version_name, digest, True


def verify(client, profile, pipeline_id, version_id, version_name, raw_ir):
    version = client.call("GET", f"/apis/v2beta1/pipelines/{pipeline_id}/versions/{version_id}")
    ok = (
        version.get("pipeline_id") == pipeline_id
        and version.get("name", version.get("display_name")) == version_name
        and not version.get("error")
        and isinstance(version.get("pipeline_spec"), (dict, list))
        and version.get("pipeline_spec") == expected_pipeline_spec(raw_ir)
    )
    return ok, version.get("error")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--endpoint", required=True, help="KFP API 地址，如 https://ani-kfp-entry.kubeflow.svc:8443")
    parser.add_argument("--ca-file", required=True, help="KFP CA 证书")
    parser.add_argument("--token-file", required=True, help="Bearer token 文件")
    parser.add_argument("--tls-server-name", default="",
                        help="证书上的服务名；用 port-forward 连 127.0.0.1 时必须指定")
    parser.add_argument("--ir-dir", help="四份 IR 目录（extract-ir.py 的输出）；--check 时可省略")
    parser.add_argument("--check", action="store_true", help="只验证连通性与权限，不写入")
    args = parser.parse_args()

    client = KFPClient(args.endpoint, args.ca_file, args.token_file, args.tls_server_name)

    if args.check:
        existing = client.pages("/apis/v2beta1/pipelines", "pipelines", {"namespace": NAMESPACE})
        print(f"连接正常，{NAMESPACE} 下可见 {len(existing)} 条 pipeline：")
        for item in existing:
            print(f"  {item.get('display_name')}  {item.get('pipeline_id')}")
        return 0

    if not args.ir_dir:
        raise SystemExit("需要 --ir-dir（先用 tools/extract-ir.py 生成）")

    results = []
    for profile in PROFILE_IDS:
        path = os.path.join(args.ir_dir, profile + ".yaml")
        if not os.path.exists(path):
            raise SystemExit(f"缺少 IR：{path}")
        raw_ir = open(path, "rb").read()

        pipeline_id, pipeline_created = ensure_pipeline(client, profile)
        version_id, version_name, digest, version_created = ensure_version(
            client, profile, pipeline_id, raw_ir)
        ok, err = verify(client, profile, pipeline_id, version_id, version_name, raw_ir)

        status = "已创建" if (pipeline_created or version_created) else "已存在"
        print(f"{profile:24} {status:4} pipeline={pipeline_id} version={version_id} "
              f"({version_name}) 校验={'通过' if ok else '失败 ' + str(err)}")
        if not ok:
            raise SystemExit("回读校验失败，停止")
        results.append((profile, pipeline_id, version_id))

    print()
    print("四条流水线已注册（服务按名称解析，不再写回 site-values）：")
    for profile, pipeline_id, version_id in results:
        print(f"  {profile:24} pipeline={pipeline_id} version={version_id}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
