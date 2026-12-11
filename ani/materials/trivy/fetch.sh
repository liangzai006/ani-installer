#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
for item in 'trivy-db:2 db.tar.gz' 'trivy-java-db:1 java-db.tar.gz'; do
  read -r image file <<< "$item"
  digest=$(oras manifest fetch "docker.changqingyun.cn/aquasecurity/$image" | python3 -c 'import json,sys; print(json.load(sys.stdin)["layers"][0]["digest"])')
  oras blob fetch --output "$file" "docker.changqingyun.cn/aquasecurity/${image%%:*}@$digest"
done
python3 - <<'PY'
import hashlib,json
from pathlib import Path
result={}
for key,name in [('db','db.tar.gz'),('javaDB','java-db.tar.gz')]:
    h=hashlib.sha256()
    with open(name,'rb') as f:
        for chunk in iter(lambda:f.read(1024*1024),b''): h.update(chunk)
    result[key]={'file':name,'sha256':h.hexdigest()}
Path('manifest.json').write_text(json.dumps(result,indent=2)+'\n')
PY
