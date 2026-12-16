<!--
Licensed to the Apache Software Foundation (ASF) under one or more
contributor license agreements.  See the NOTICE file distributed with
this work for additional information regarding copyright ownership.
The ASF licenses this file to You under the Apache License, Version 2.0
(the "License"); you may not use this file except in compliance with
the License.  You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
-->

# ServiceNow Plugin

Collects ServiceNow incidents per business service and converts them into domain-layer issues of type
`INCIDENT`, which the DORA plugin uses for the change failure rate and failed deployment recovery time.

User documentation: [Configuration/ServiceNow](https://devlake.apache.org/docs/Configuration/ServiceNow).

## API usage

| Request | Purpose |
| :--- | :--- |
| `GET api/now/table/cmdb_ci_service?sysparm_query=nameLIKE<search>^ORDERBYname` | Scope picker: business services, paged with `sysparm_offset`/`sysparm_limit` |
| `GET api/now/table/incident?sysparm_query=business_service=<sys_id>[^<extra query>][^sys_updated_on>=<since - 24h>]^ORDERBYsys_created_on^ORDERBYsys_id&sysparm_display_value=all` | Incidents of one business service; pages are fetched concurrently using `X-Total-Count` |
| `POST oauth_token.do` (`grant_type=password`) | Access token, only with the `OAuth2Password` auth method |

Notes on the design:

- `sysparm_display_value=all` returns both the stored value and the label of each field. Date-times are read from the
  stored value, which is UTC; the label uses the time zone and format of the API user.
- Date-time literals in an encoded query are interpreted in the API user's time zone. The incremental window therefore
  starts 24 hours before the previous run, which covers every UTC offset; incidents seen twice are updated in place.
- Records are ordered by creation time, not update time, so an incident updated during the collection keeps its page.
- `^NQ` (a new, ORed query) and `ORDERBY` are rejected in the extra query, since they would bypass the business
  service filter or the paging order.

## Subtasks

1. `collectIncidents`: `_raw_servicenow_incidents` (stateful, incremental by `sys_updated_on`)
2. `extractIncidents`: `_tool_servicenow_incidents`
3. `convertServices`: `boards`
4. `convertIncidents`: `issues`, `board_issues`, `issue_assignees`

## Testing

- Unit tests: `go test ./plugins/servicenow/...`
- E2E (CSV fixtures): `E2E_DB_URL=... go test ./plugins/servicenow/e2e/`
