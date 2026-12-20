#!/usr/bin/env python3
"""OpenAPI 契约 vs 实际路由漂移检查（0 漂移门禁）。

比较 api/openapi/octopus.v1.yaml 声明的操作与 Go 代码注册的路由
（internal/modules/**/transport/http）。任一方向漂移都以非零码退出。
"""
import glob
import re
import sys

import yaml

DOC = "api/openapi/octopus.v1.yaml"
ROUTE_RE = re.compile(r'r\.(GET|POST|PUT|PATCH|DELETE)\("(/api/[^"]+)"')
METHODS = ("get", "post", "put", "patch", "delete")


def main() -> int:
    doc = yaml.safe_load(open(DOC))
    base = (doc.get("servers") or [{}])[0].get("url", "")

    actual = set()
    for f in glob.glob("internal/modules/**/transport/http/*.go", recursive=True):
        for m in ROUTE_RE.finditer(open(f).read()):
            actual.add((m.group(1), m.group(2)))

    declared = set()
    for p, item in (doc.get("paths") or {}).items():
        for method in METHODS:
            if method in (item if isinstance(item, dict) else {}):
                declared.add((method.upper(), base + p))

    norm = lambda m, p: (m, re.sub(r":(\w+)", r"{\1}", p))
    actual_n = {norm(*x) for x in actual}
    declared_n = {norm(*x) for x in declared}

    missing = sorted(actual_n - declared_n)
    ghosts = sorted(declared_n - actual_n)
    for m, p in missing:
        print(f"MISSING-FROM-CONTRACT {m:6} {p}")
    for m, p in ghosts:
        print(f"GHOST-IN-CONTRACT    {m:6} {p}")
    print(f"routes={len(actual_n)} declared={len(declared_n)} drift={len(missing) + len(ghosts)}")
    return 1 if (missing or ghosts) else 0


if __name__ == "__main__":
    sys.exit(main())
