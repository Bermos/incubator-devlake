/*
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
*/

package tasks

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/apache/devlake/plugins/servicenow/models/raw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// a record as returned by the Table API with sysparm_display_value=all and
// sysparm_exclude_reference_link=true; the display values of the dates use the
// user's time zone (CET here) and must be ignored
const resolvedIncidentJson = `{
	"sys_id": {"display_value": "9d385017c611228701d22104cc95c371", "value": "9d385017c611228701d22104cc95c371"},
	"number": {"display_value": "INC0010001", "value": "INC0010001"},
	"short_description": {"display_value": "Checkout returns 502", "value": "Checkout returns 502"},
	"description": {"display_value": "Customers cannot pay", "value": "Customers cannot pay"},
	"state": {"display_value": "Resolved", "value": "6"},
	"priority": {"display_value": "1 - Critical", "value": "1"},
	"urgency": {"display_value": "1 - High", "value": "1"},
	"impact": {"display_value": "1 - High", "value": "1"},
	"severity": {"display_value": "1 - High", "value": "1"},
	"category": {"display_value": "Software", "value": "software"},
	"business_service": {"display_value": "Webshop [P1]", "value": "27d32778c0a8000b00db970eeaa60f16"},
	"cmdb_ci": {"display_value": "webshop-api", "value": "b0c4030ac0a800090152e7a4564ca36c"},
	"assignment_group": {"display_value": "Webshop Ops", "value": "8a4dde73c6112278017a6a4baf547aa7"},
	"assigned_to": {"display_value": "Alice Example", "value": "46d44a23a9fe19810012d100cca80666"},
	"opened_by": {"display_value": "Bob Example", "value": "681ccaf9c0a8016400b98a06818d57c7"},
	"opened_at": {"display_value": "2026-03-01 11:00:00", "value": "2026-03-01 10:00:00"},
	"resolved_at": {"display_value": "2026-03-01 12:30:00", "value": "2026-03-01 11:30:00"},
	"closed_at": {"display_value": "", "value": ""},
	"sys_created_on": {"display_value": "2026-03-01 11:00:05", "value": "2026-03-01 10:00:05"},
	"sys_updated_on": {"display_value": "2026-03-01 12:30:00", "value": "2026-03-01 11:30:00"}
}`

func TestExtractIncident(t *testing.T) {
	r := &raw.Incident{}
	require.NoError(t, json.Unmarshal([]byte(resolvedIncidentJson), r))
	incident, err := ExtractIncident(7, "https://example.service-now.com/", r)
	require.Nil(t, err)

	assert.Equal(t, uint64(7), incident.ConnectionId)
	assert.Equal(t, "9d385017c611228701d22104cc95c371", incident.SysId)
	assert.Equal(t, "INC0010001", incident.Number)
	assert.Equal(t, "https://example.service-now.com/incident.do?sys_id=9d385017c611228701d22104cc95c371", incident.Url)
	assert.Equal(t, "6", incident.State)
	assert.Equal(t, "Resolved", incident.StateName)
	assert.Equal(t, "1 - Critical", incident.PriorityName)
	assert.Equal(t, "Software", incident.Category)
	assert.Equal(t, "27d32778c0a8000b00db970eeaa60f16", incident.BusinessServiceId)
	assert.Equal(t, "Webshop [P1]", incident.BusinessServiceName)
	assert.Equal(t, "Alice Example", incident.AssignedToName)
	assert.Equal(t, time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC), *incident.OpenedAt)
	assert.Equal(t, time.Date(2026, 3, 1, 11, 30, 0, 0, time.UTC), *incident.ResolvedAt)
	assert.Nil(t, incident.ClosedAt)
	assert.Equal(t, time.Date(2026, 3, 1, 10, 0, 5, 0, time.UTC), incident.SysCreatedOn)
}

func TestExtractIncident_RejectsRecordsWithoutDisplayValueAll(t *testing.T) {
	// with the default sysparm_display_value=false, fields are plain strings
	r := &raw.Incident{}
	err := json.Unmarshal([]byte(`{"sys_id": "abc", "number": "INC1"}`), r)
	assert.Error(t, err)
	_, extractErr := ExtractIncident(1, "", &raw.Incident{})
	assert.NotNil(t, extractErr)
}

func TestExtractIncident_InvalidDate(t *testing.T) {
	r := &raw.Incident{}
	require.NoError(t, json.Unmarshal([]byte(resolvedIncidentJson), r))
	r.ResolvedAt.Value = "01.03.2026 11:30"
	_, err := ExtractIncident(1, "", r)
	assert.NotNil(t, err)
}

func TestTruncateCountsRunes(t *testing.T) {
	assert.Equal(t, "äöü", truncate("äöüß", 3))
	assert.Equal(t, "abc", truncate("abc", 3))
}
