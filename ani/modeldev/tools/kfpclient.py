"""HTTP client helper for the ModelDev KFP tools.

支持 --tls-server-name：用 kubectl port-forward 时连的是 127.0.0.1，
但 KFP 证书只签给 ani-kfp-entry.kubeflow.svc，需要指定 SNI 名才能通过校验。
"""
import http.client
import json
import socket
import ssl
import urllib.parse


class TLSConnection(http.client.HTTPSConnection):
    def __init__(self, host, port, context, server_hostname, timeout=30):
        super().__init__(host, port, timeout=timeout, context=context)
        self._server_hostname = server_hostname or host

    def connect(self):
        sock = socket.create_connection((self.host, self.port), self.timeout)
        self.sock = self._context.wrap_socket(sock, server_hostname=self._server_hostname)


class KFPClient:
    def __init__(self, endpoint, ca_file, token_file, tls_server_name=""):
        parsed = urllib.parse.urlsplit(endpoint)
        if parsed.scheme != "https" or not parsed.hostname or parsed.query or parsed.fragment:
            raise SystemExit("endpoint 必须是 https://host[:port] 形式")
        self.host = parsed.hostname
        self.port = parsed.port or 443
        self.prefix = parsed.path.rstrip("/")
        self.server_name = tls_server_name or self.host
        self.context = ssl.create_default_context(cafile=ca_file)
        with open(token_file, encoding="utf-8") as fh:
            self.token = fh.read().strip()
        if not self.token:
            raise SystemExit("token 文件为空")

    def call(self, method, path, body=None, content_type="application/json"):
        conn = TLSConnection(self.host, self.port, self.context, self.server_name)
        try:
            conn.request(method, self.prefix + path, body=body, headers=self._headers(body, content_type))
            resp = conn.getresponse()
            raw = resp.read()
            status = resp.status
        finally:
            conn.close()

        if status >= 400:
            detail = raw.decode("utf-8", "replace")[:400]
            raise SystemExit(
                f"{method} {path} 失败（HTTP {status}）：{detail}\n"
                "提示：KFP 以调用者身份做 SubjectAccessReview，"
                "该身份需要对 ani-system 下的 pipelines / pipeline_versions 具备 list + create 权限。"
            )
        if not raw:
            return {}
        try:
            return json.loads(raw)
        except json.JSONDecodeError:
            raise SystemExit(f"{method} {path} 返回非 JSON：{raw[:200]!r}")

    def _headers(self, body, content_type):
        headers = {"Authorization": "Bearer " + self.token}
        if body is not None:
            headers["Content-Type"] = content_type
        return headers

    def pages(self, path, key, params):
        """Read every page of one list endpoint.

        KFP versions differ in default page size, but all expose page_token and
        next_page_token. A bounded page size keeps list responses small enough
        for every supported server.
        """
        query_base = dict(params)
        query_base.setdefault("page_size", 20)
        items = []
        token = ""
        seen = set()
        while True:
            query = dict(query_base)
            if token:
                query["page_token"] = token
            payload = self.call("GET", f"{path}?{urllib.parse.urlencode(query)}")
            page = payload.get(key) or []
            if not isinstance(page, list):
                raise SystemExit(f"{path} 返回的 {key} 不是数组")
            items.extend(page)
            token = payload.get("next_page_token") or ""
            if not token:
                return items
            if token in seen:
                raise SystemExit(f"{path} 分页 token 重复")
            seen.add(token)
