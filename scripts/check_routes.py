#!/usr/bin/env python3
"""Prueft, ob Gateway, Dienste und Oberflaeche dieselben API-Pfade verwenden.

1. Jeder Dienst-Pfad (Go-Router) braucht eine Traefik-Regel, die zum selben Dienst zeigt.
2. Jeder Pfad, den die Oberflaeche aufruft, braucht eine Traefik-Regel.

Aufruf: python scripts/check_routes.py   (Exit-Code 1 bei Luecken)
"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
RULE = re.compile(r"routers\.([a-z]+)\.rule=([^\"\n]+)")
MATCHER = re.compile(r"(PathPrefix|Path)\(`([^`]+)`\)")
GO_ROUTE = re.compile(r"\.(?:Route|Mount|Get|Post|Put|Patch|Delete)\(\"(/api/v1/[^\"]+)\"")
UI_ABSOLUTE = re.compile(r"[`'\"](/api/v1/[^`'\"?$]*)")


def load_rules():
    text = (ROOT / "docker-compose.yml").read_text(encoding="utf-8")
    rules = []
    for service, rule in RULE.findall(text):
        if service != "frontend":
            rules += [(kind, path, service) for kind, path in MATCHER.findall(rule)]
    return rules


def owner(path, rules):
    """Dienst, an den Traefik den Pfad schickt (laengste passende Regel)."""
    hits = [
        (len(prefix), service)
        for kind, prefix, service in rules
        if (path == prefix if kind == "Path" else path.startswith(prefix))
    ]
    return max(hits)[1] if hits else None


def backend_gaps(rules):
    for service_dir in sorted((ROOT / "services").iterdir()):
        for source in service_dir.rglob("*.go"):
            if source.name.endswith("_test.go"):
                continue
            for path in GO_ROUTE.findall(source.read_text(encoding="utf-8")):
                target = owner(path.split("{")[0].rstrip("/") + "/", rules)
                if target != service_dir.name:
                    yield f"Dienst {service_dir.name}: {path} -> Gateway-Ziel {target}"


def frontend_gaps(rules):
    for source in sorted((ROOT / "frontend" / "src").rglob("*.ts*")):
        text = source.read_text(encoding="utf-8")
        for path in sorted(set(UI_ABSOLUTE.findall(text))):
            if path != "/api/v1/" and owner(path, rules) is None:
                yield f"{source.relative_to(ROOT).as_posix()}: {path}"


def main():
    rules = load_rules()
    gaps = sorted(set(backend_gaps(rules))) + list(frontend_gaps(rules))
    for gap in gaps:
        print(gap)
    print(f"{len(gaps)} Luecken bei {len(rules)} Gateway-Regeln")
    return 1 if gaps else 0


if __name__ == "__main__":
    sys.exit(main())
