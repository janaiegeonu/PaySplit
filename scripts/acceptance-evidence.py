#!/usr/bin/env python3
"""Summarize actual Go verbose test outcomes; fail closed on empty evidence."""
import re, sys, collections
from pathlib import Path
counts=collections.Counter(); skipped=[]; failures=[]; top_pass=0
for line in Path(sys.argv[1]).read_text(errors='replace').splitlines():
    m=re.match(r'^(\s*)--- (PASS|FAIL|SKIP): (\S+)',line)
    if not m: continue
    indent,status,name=m.groups(); counts[status]+=1
    if status=='PASS' and not indent: top_pass+=1
    if status=='SKIP': skipped.append(name)
    if status=='FAIL': failures.append(name)
report='Test and subtest outcomes: '+str(dict(counts))+'\nTop-level passes: '+str(top_pass)+'\nSkipped (not passes):\n'+'\n'.join(skipped)+'\nFailed:\n'+'\n'.join(failures)+'\n'
Path(sys.argv[2]).write_text(report)
sys.exit(0 if top_pass and not failures else 1)
