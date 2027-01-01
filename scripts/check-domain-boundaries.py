"""Check transitive production imports in the Go application layer. Python 3.9+."""
import subprocess
from pathlib import Path
import sys
repo = Path(sys.argv[1] if len(sys.argv)>1 else ".").resolve()
core = repo/"services"/"core"
if not (core/"go.mod").is_file(): sys.exit("Укажите корень Репет")
def go(*args):
    return subprocess.check_output(["go","list","-mod=readonly",*args],cwd=core,text=True).strip()
module=go("-m","-f","{{.Path}}")
for layer,denied in [("application",["internal/httpapi","internal/store"]),("domain",["internal/httpapi","internal/store","internal/application"])]:
    roots=[module+"/"+name for name in denied]+["github.com/jackc/pgx","database/sql"]
    deps=go("-f",'{{range .Deps}}{{println .}}{{end}}',"./internal/"+layer+"/...").splitlines()
    bad=sorted({d for d in deps if any(d==r or d.startswith(r+"/") for r in roots)})
    if bad: sys.exit(layer+" -> "+", ".join(bad))
    print(layer,"OK")
