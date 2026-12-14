"""Build the offline collector without starting Harbor or opening a connection."""
import ast
from pathlib import Path
import zipfile

root = Path(__file__).resolve().parents[1]
ops = root / 'ops'
source = (ops / 'continuity.py').read_text()
tree = ast.parse(source)
digest, = (n for n in tree.body if isinstance(n, ast.FunctionDef) and n.name == 'configuration_digest')
# Include the scope computation alone. No timer, backup or monitor entry point.
module = '''from pathlib import Path
import hashlib
import json
STATUS = Path('/var/lib/harbor-status')
''' + ast.get_source_segment(source, digest) + '\n'
target = root / 'dist' / 'harbor-evidence.pyz'
target.parent.mkdir(exist_ok=True)
with zipfile.ZipFile(target,'w') as archive:
    archive.writestr('continuity.py', module)
    archive.write(ops / 'proof.py','proof.py')
    archive.write(ops / 'observation.py','__main__.py')
print(target)
