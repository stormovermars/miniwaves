#!/bin/sh
# Copies internal/mw/agents.md (`mw help agents`) into the mw skill's marked block. TestHelpAgentsMatchesSkill checks they match.
cd "$(dirname "$0")/.." || exit 1
python3 - <<'PY'
p='plugins/mw/skills/mw/SKILL.md'
s=open(p).read()
a=open('internal/mw/agents.md').read().strip()
b,e='<!-- mw-help-agents:begin -->\n','\n<!-- mw-help-agents:end -->'
i,j=s.index(b)+len(b),s.index(e)
open(p,'w').write(s[:i]+a+s[j:])
PY
