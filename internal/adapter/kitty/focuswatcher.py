# revier writes this file, and its kitty view loads it into each kitty window
# it opens over hc, with launch --watcher. On each window that gains the
# focus it moves that window's hc panel to the front of its instance's list
# in kitty-view-focus.json, beside this file, so a window opened again over
# the instance can make current what had the focus last. revier reads the
# file; nothing else writes it.
import json
import os

_FILE = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'kitty-view-focus.json')

# How many instances, and how many panels of one, the file keeps: the oldest
# go first.
_KEEP = 64


def on_focus_change(boss, window, data):
    if not data.get('focused'):
        return
    instance = window.user_vars.get('REVIER_VIEW_INSTANCE')
    panel = window.user_vars.get('REVIER_VIEW_PANEL')
    if not instance or not panel:
        return
    try:
        with open(_FILE) as f:
            seen = json.load(f)
        if not isinstance(seen, dict):
            seen = {}
    except (OSError, ValueError):
        seen = {}
    panels = [p for p in seen.pop(instance, []) if p != panel]
    seen[instance] = ([panel] + panels)[:_KEEP]
    while len(seen) > _KEEP:
        seen.pop(next(iter(seen)))
    tmp = '%s.%d' % (_FILE, os.getpid())
    try:
        with open(tmp, 'w') as f:
            json.dump(seen, f)
        os.replace(tmp, _FILE)
    except OSError:
        pass
