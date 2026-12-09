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
	"time"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/models"
	"github.com/apache/devlake/plugins/servicenow/models/raw"
)

var _ plugin.SubTaskEntryPoint = ExtractIncidents

var ExtractIncidentsMeta = plugin.SubTaskMeta{
	Name:             "extractIncidents",
	EntryPoint:       ExtractIncidents,
	EnabledByDefault: true,
	Description:      "Extract raw ServiceNow incidents into the tool layer",
	DomainTypes:      []string{plugin.DOMAIN_TYPE_TICKET},
	DependencyTables: []string{RAW_INCIDENTS_TABLE},
	ProductTables:    []string{models.Incident{}.TableName()},
}

func ExtractIncidents(taskCtx plugin.SubTaskContext) errors.Error {
	data := taskCtx.GetData().(*ServiceNowTaskData)
	extractor, err := api.NewStatefulApiExtractor(&api.StatefulApiExtractorArgs[raw.Incident]{
		SubtaskCommonArgs: &api.SubtaskCommonArgs{
			SubTaskContext: taskCtx,
			Table:          RAW_INCIDENTS_TABLE,
			Params:         data.Options.GetParams(),
		},
		Extract: func(rawIncident *raw.Incident, _ *api.RawData) ([]any, errors.Error) {
			incident, err := ExtractIncident(data.Options.ConnectionId, data.Endpoint, rawIncident)
			if err != nil {
				return nil, err
			}
			return []any{incident}, nil
		},
	})
	if err != nil {
		return err
	}
	return extractor.Execute()
}

// ExtractIncident maps one Table API record (requested with sysparm_display_value=all)
// to the tool layer
func ExtractIncident(connectionId uint64, endpoint string, r *raw.Incident) (*models.Incident, errors.Error) {
	if r.SysId.Value == "" {
		return nil, errors.Default.New("incident without sys_id, was it requested with sysparm_display_value=all?")
	}
	incident := &models.Incident{
		ConnectionId:        connectionId,
		SysId:               r.SysId.Value,
		Number:              r.Number.Value,
		ShortDescription:    truncate(r.ShortDescription.Value, 255),
		Description:         r.Description.Value,
		State:               r.State.Value,
		StateName:           r.State.DisplayValue,
		Priority:            r.Priority.Value,
		PriorityName:        r.Priority.DisplayValue,
		Urgency:             r.Urgency.Value,
		UrgencyName:         r.Urgency.DisplayValue,
		Impact:              r.Impact.Value,
		ImpactName:          r.Impact.DisplayValue,
		Severity:            r.Severity.Value,
		SeverityName:        r.Severity.DisplayValue,
		Category:            r.Category.DisplayValue,
		BusinessServiceId:   r.BusinessService.Value,
		BusinessServiceName: r.BusinessService.DisplayValue,
		CmdbCiId:            r.CmdbCi.Value,
		CmdbCiName:          r.CmdbCi.DisplayValue,
		AssignmentGroupId:   r.AssignmentGroup.Value,
		AssignmentGroupName: r.AssignmentGroup.DisplayValue,
		AssignedToId:        r.AssignedTo.Value,
		AssignedToName:      r.AssignedTo.DisplayValue,
		OpenedById:          r.OpenedBy.Value,
		OpenedByName:        r.OpenedBy.DisplayValue,
	}
	if endpoint != "" {
		incident.Url = endpoint + "incident.do?sys_id=" + incident.SysId
	}
	var err errors.Error
	if incident.OpenedAt, err = parseSnowTime(r.OpenedAt); err != nil {
		return nil, err
	}
	if incident.ResolvedAt, err = parseSnowTime(r.ResolvedAt); err != nil {
		return nil, err
	}
	if incident.ClosedAt, err = parseSnowTime(r.ClosedAt); err != nil {
		return nil, err
	}
	created, err := parseSnowTime(r.SysCreatedOn)
	if err != nil {
		return nil, err
	}
	updated, err := parseSnowTime(r.SysUpdatedOn)
	if err != nil {
		return nil, err
	}
	if created == nil || updated == nil {
		return nil, errors.Default.New("incident " + incident.Number + " has no sys_created_on/sys_updated_on")
	}
	incident.SysCreatedOn, incident.SysUpdatedOn = *created, *updated
	return incident, nil
}

// parseSnowTime parses the stored value of a glide_date_time field, which the Table API
// returns in UTC as "2006-01-02 15:04:05" (the display value uses the user's time zone
// and format and is ignored)
func parseSnowTime(field raw.Field) (*time.Time, errors.Error) {
	if field.Value == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(snowDateTimeLayout, field.Value, time.UTC)
	if err != nil {
		return nil, errors.Default.Wrap(err, "unexpected ServiceNow date-time "+field.Value)
	}
	return &t, nil
}

func truncate(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}
