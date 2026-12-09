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
	"testing"
	"time"

	"github.com/apache/devlake/core/models/domainlayer/ticket"
	"github.com/apache/devlake/plugins/servicenow/models"
	"github.com/stretchr/testify/assert"
)

func at(hour, minute int) *time.Time {
	t := time.Date(2026, 3, 1, hour, minute, 0, 0, time.UTC)
	return &t
}

func TestConvertIncident_StateMapping(t *testing.T) {
	cases := []struct {
		state  string
		status string
	}{
		{"1", ticket.TODO},
		{"2", ticket.IN_PROGRESS},
		{"3", ticket.IN_PROGRESS},
		{"6", ticket.DONE},
		{"7", ticket.DONE},
		{"8", ticket.DONE},
	}
	for _, c := range cases {
		issue, known := ConvertIncident(&models.Incident{State: c.state, SysCreatedOn: *at(9, 0), SysUpdatedOn: *at(12, 0)}, "id")
		assert.True(t, known, c.state)
		assert.Equal(t, c.status, issue.Status, c.state)
		assert.Equal(t, ticket.INCIDENT, issue.Type)
	}
}

func TestConvertIncident_CustomStateFallsBackToTimestamps(t *testing.T) {
	issue, known := ConvertIncident(&models.Incident{State: "101", SysCreatedOn: *at(9, 0), SysUpdatedOn: *at(12, 0)}, "id")
	assert.False(t, known)
	assert.Equal(t, ticket.IN_PROGRESS, issue.Status)
	assert.Nil(t, issue.ResolutionDate)

	issue, known = ConvertIncident(&models.Incident{State: "101", ClosedAt: at(11, 0), SysCreatedOn: *at(9, 0), SysUpdatedOn: *at(12, 0)}, "id")
	assert.False(t, known)
	assert.Equal(t, ticket.DONE, issue.Status)
	assert.Equal(t, at(11, 0), issue.ResolutionDate)
}

func TestConvertIncident_ResolvedUsesOpenedAtAndResolvedAt(t *testing.T) {
	incident := &models.Incident{
		Number: "INC1", State: "7", StateName: "Closed", PriorityName: "1 - Critical",
		OpenedAt: at(10, 0), ResolvedAt: at(11, 30), ClosedAt: at(15, 0),
		SysCreatedOn: *at(10, 1), SysUpdatedOn: *at(15, 0),
		AssignedToId: "u1", AssignedToName: "Alice", CmdbCiName: "webshop-api",
	}
	issue, _ := ConvertIncident(incident, "servicenow:Incident:1:x")
	assert.Equal(t, "servicenow:Incident:1:x", issue.Id)
	assert.Equal(t, "INC1", issue.IssueKey)
	assert.Equal(t, "Closed", issue.OriginalStatus)
	assert.Equal(t, "1 - Critical", issue.Priority)
	assert.Equal(t, "webshop-api", issue.Component)
	assert.Equal(t, at(10, 0), issue.CreatedDate)
	assert.Equal(t, at(11, 30), issue.ResolutionDate)
	assert.Equal(t, uint(90), *issue.LeadTimeMinutes)
	assert.Equal(t, "Alice", issue.AssigneeName)
}

func TestConvertIncident_ResolutionFallbacks(t *testing.T) {
	// canceled without being resolved: closed_at
	issue, _ := ConvertIncident(&models.Incident{State: "8", ClosedAt: at(12, 0), SysCreatedOn: *at(10, 0), SysUpdatedOn: *at(13, 0)}, "id")
	assert.Equal(t, at(12, 0), issue.ResolutionDate)
	assert.Equal(t, at(10, 0), issue.CreatedDate, "falls back to sys_created_on without opened_at")
	assert.Equal(t, uint(120), *issue.LeadTimeMinutes)

	// neither resolved_at nor closed_at: the update time
	issue, _ = ConvertIncident(&models.Incident{State: "6", SysCreatedOn: *at(10, 0), SysUpdatedOn: *at(13, 0)}, "id")
	assert.Equal(t, at(13, 0), issue.ResolutionDate)
}

func TestConvertIncident_ResolvedBeforeOpenedHasNoLeadTime(t *testing.T) {
	// incidents recorded after the fact can have opened_at after resolved_at
	issue, _ := ConvertIncident(&models.Incident{State: "6", OpenedAt: at(12, 0), ResolvedAt: at(11, 0), SysCreatedOn: *at(12, 0), SysUpdatedOn: *at(12, 0)}, "id")
	assert.Equal(t, at(11, 0), issue.ResolutionDate)
	assert.Nil(t, issue.LeadTimeMinutes)
}

func TestConvertIncident_OpenIncidentHasNoResolution(t *testing.T) {
	issue, _ := ConvertIncident(&models.Incident{State: "2", ResolvedAt: at(11, 0), SysCreatedOn: *at(10, 0), SysUpdatedOn: *at(11, 0)}, "id")
	assert.Equal(t, ticket.IN_PROGRESS, issue.Status)
	assert.Nil(t, issue.ResolutionDate, "resolved_at is ignored while the incident is open")
	assert.Nil(t, issue.LeadTimeMinutes)
}
