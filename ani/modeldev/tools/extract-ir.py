#!/usr/bin/env python3
"""从渲染出的 materials ConfigMap 中提取四份 IR。

用途：在目标 KFP 手工注册流水线时，需要「该环境实际使用的 IR 文件」和对应的版本名。
因为换 registry 后 IR 内的镜像路径前缀会变，sha256 也随之改变，不能直接用仓库原始文件。

用法：
    # 从清单里的 materials ConfigMap 取出该环境的 IR
    python3 tools/extract-ir.py deploy/kubernetes/ani-modeldev.yaml /tmp/md-ir

输出：
    /tmp/md-ir/<profile>.yaml   四份可直接上传到 KFP 的 IR
    stdout 打印每个 profile 的版本名（= ir-<sha256 前16位>）
"""
import argparse
import hashlib
import os
import sys

PROFILES = [
    "modeldev-mlp-cpu",
    "modeldev-mlp-gpu",
    "modeldev-sft-lora-cpu",
    "modeldev-sft-lora-gpu",
]

try:
    import yaml
except ImportError:
    sys.exit("需要 PyYAML：pip install pyyaml")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("rendered", help="含 materials ConfigMap 的清单文件（deploy/kubernetes/ani-modeldev.yaml）")
    parser.add_argument("outdir", help="IR 输出目录（必须不存在或为空）")
    args = parser.parse_args()

    with open(args.rendered, encoding="utf-8") as fh:
        docs = [d for d in yaml.safe_load_all(fh) if d]

    data = None
    for doc in docs:
        if doc.get("kind") == "ConfigMap" and any(k.startswith("ir__") for k in (doc.get("data") or {})):
            data = doc["data"]
            break
    if data is None:
        sys.exit("未找到含 ir__ 键的 ConfigMap；请确认清单里包含 materials ConfigMap")

    os.makedirs(args.outdir, exist_ok=True)

    missing = []
    for profile in PROFILES:
        key = f"ir__{profile}.yaml"
        if key not in data:
            missing.append(profile)
            continue
        raw = data[key]
        digest = hashlib.sha256(raw.encode("utf-8")).hexdigest()
        path = os.path.join(args.outdir, f"{profile}.yaml")
        with open(path, "w", encoding="utf-8", newline="") as fh:
            fh.write(raw)
        print(f"{profile:24} version_name=ir-{digest[:16]}  file={path}")

    if missing:
        sys.exit(f"缺少 IR：{', '.join(missing)}")


if __name__ == "__main__":
    main()
