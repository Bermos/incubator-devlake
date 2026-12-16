#!/usr/bin/env python3
# Licensed to the Apache Software Foundation (ASF) under one or more
# contributor license agreements.  See the NOTICE file distributed with
# this work for additional information regarding copyright ownership.
# The ASF licenses this file to You under the Apache License, Version 2.0
# (the "License"); you may not use this file except in compliance with
# the License.  You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""
Checks that the dashboards in grafana/dashboards can be provisioned by the
bundled Grafana and imported into any other Grafana instance.

The image provisions grafana/dashboards/*.json plus either mysql/ or
postgresql/ (see entrypoint.sh). For each of these two sets:

- the top-level "id" is null or absent. It is the database id of the Grafana
  instance the dashboard was exported from; importing a dashboard with an id
  fails when that id belongs to another dashboard there.
- every dashboard has a "uid", and uids are unique.
- every /d/<uid> link points at a dashboard of the same set.
- link urls do not start with "/grafana/". Grafana adds its own sub path
  (root_url) to links that start with "/", so "/d/<uid>" works both in the
  bundled Grafana (served from /grafana) and in one served from "/".

Usage: check-dashboards.py [dashboards dir]   (default: grafana/dashboards)
Only the Python standard library is needed.
"""

import json
import re
import sys
from pathlib import Path

# /d/<uid>; uids built at render time from variables (/d/${...}) are skipped.
DASHBOARD_LINK = re.compile(r'/d/([A-Za-z0-9_-]+)')
SUB_PATH_URL = re.compile(r'^/grafana/')


def strings_with_key(obj, key=None):
    """Yields (key, value) for every string in the JSON document."""
    if isinstance(obj, dict):
        for k, v in obj.items():
            yield from strings_with_key(v, k)
    elif isinstance(obj, list):
        for v in obj:
            yield from strings_with_key(v, key)
    elif isinstance(obj, str):
        yield key, obj


def main() -> int:
    root = Path(sys.argv[1] if len(sys.argv) > 1 else 'grafana/dashboards')
    shared = sorted(root.glob('*.json'))
    sets = {db: shared + sorted((root / db).glob('*.json')) for db in ('mysql', 'postgresql')}

    dashboards = {}
    errors = []
    for path in sorted(set(shared).union(*sets.values())):
        try:
            with open(path, encoding='utf-8') as f:
                dashboards[path] = json.load(f)
        except json.JSONDecodeError as e:
            errors.append(f'{path}: invalid JSON: {e}')

    for path, d in dashboards.items():
        if d.get('id') is not None:
            errors.append(f'{path}: top-level "id" must be null, found {d["id"]!r}')
        if not d.get('uid'):
            errors.append(f'{path}: "uid" is missing')
        for key, value in strings_with_key(d):
            if key == 'url' and SUB_PATH_URL.match(value):
                errors.append(f'{path}: link url {value!r} hard-codes the /grafana sub path, use "/d/..."')

    for db, paths in sets.items():
        uids = {}
        for path in paths:
            uid = dashboards.get(path, {}).get('uid')
            if uid in uids:
                errors.append(f'{path}: uid {uid!r} is also used by {uids[uid]} ({db} set)')
            elif uid:
                uids[uid] = path
        for path in paths:
            links = set()
            for _, value in strings_with_key(dashboards.get(path, {})):
                links.update(DASHBOARD_LINK.findall(value))
            for uid in sorted(links - uids.keys()):
                errors.append(f'{path}: links to /d/{uid}, which is not a dashboard of the {db} set')

    for e in sorted(set(errors)):
        print(e)
    if errors:
        print(f'\n{len(set(errors))} problem(s) found in {root}')
        return 1
    print(f'{len(dashboards)} dashboards in {root} OK')
    return 0


if __name__ == '__main__':
    sys.exit(main())
