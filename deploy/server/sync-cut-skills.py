"""Refresh bundled previews from a local huahua-cut-rebuild checkout."""
from pathlib import Path
import json
import sys

root = Path(sys.argv[1]) / 'services/core-engine/internal/cut/skillpack'
data = {key: (root / key / 'SKILL.md').read_text(encoding='utf8')
        for key in ('manju-single', 'manju-bilingual')}
dest = Path(__file__).resolve().parents[2] / 'apps/webmaster-admin/skill-data.js'
dest.write_bytes(('window.cutSkillText = ' + json.dumps(data, ensure_ascii=False, indent=2) + ';\n').encode())
