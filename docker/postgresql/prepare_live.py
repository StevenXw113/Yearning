import json
import os
from pathlib import Path

os.chdir(Path(__file__).resolve().parent)
os.umask(0o077)
private=Path('private')
config={name:(private/name).read_text().strip() for name in ['admin','change','query']}
config.update(host='127.0.0.1',port=15432,standby_port=15433,database='yearning_pg')
(private/'live.json').write_text(json.dumps(config))
os.chmod(private/'live.json',0o600)
