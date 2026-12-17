"""运行后，在 Chrome 打开终端显示的地址。示例只提供虚构的服务列表。"""
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import urlsplit

PAGE = """<!doctype html><html lang="zh-CN"><meta charset="utf-8">
<title>OpsFlow MCP 服务示例</title><main><h1>服务列表</h1>
<table><thead><tr><th>服务</th><th>端口</th></tr></thead>
<tbody><tr><td>demo-api</td><td>8080</td></tr>
<tr><td>demo-worker</td><td>9090</td></tr></tbody></table></main></html>""".encode()


class Demo(BaseHTTPRequestHandler):
    def do_GET(self):
        if urlsplit(self.path).path != "/k8s/services":
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(PAGE)))
        self.end_headers()
        self.wfile.write(PAGE)


if __name__ == "__main__":
    with HTTPServer(("127.0.0.1", 8765), Demo) as server:
        print("http://127.0.0.1:8765/k8s/services?appId=1&env=test&namespace=demo", flush=True)
        server.serve_forever()
