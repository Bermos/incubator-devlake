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

	"github.com/apache/devlake/core/dal"
	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/models/domainlayer"
	"github.com/apache/devlake/core/models/domainlayer/didgen"
	"github.com/apache/devlake/core/models/domainlayer/ticket"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/models"
)

var _ plugin.SubTaskEntryPoint = ConvertIncidents

var ConvertIncidentsMeta = plugin.SubTaskMeta{
	Name:             "convertIncidents",
	EntryPoint:       ConvertIncidents,
	EnabledByDefault: true,
	Description:      "Convert ServiceNow incidents into domain layer issues of type INCIDENT",
	DomainTypes:      []string{plugin.DOMAIN_TYPE_TICKET},
	DependencyTables: []string{models.Incident{}.TableName()},
	ProductTables: []string{
		ticket.Issue{}.TableName(),
		ticket.BoardIssue{}.TableName(),
		ticket.IssueAssignee{}.TableName(),
	},
}

// ServiceNow's out-of-the-box incident states (the "state" choice list of table incident)
const (
	stateNew        = "1"
	stateInProgress = "2"
	stateOnHold     = "3"
	stateResolved   = "6"
	stateClosed     = "7"
	stateCanceled   = "8"
)

func ConvertIncidents(taskCtx plugin.SubTaskContext) errors.Error {
	db := taskCtx.GetDal()
	data := taskCtx.GetData().(*ServiceNowTaskData)
	logger := taskCtx.GetLogger()
	issueIdGen := didgen.NewDomainIdGenerator(&models.Incident{})
	boardId := didgen.NewDomainIdGenerator(&models.Service{}).Generate(data.Options.ConnectionId, data.Options.ServiceId)

	converter, err := api.NewStatefulDataConverter(&api.StatefulDataConverterArgs[models.Incident]{
		SubtaskCommonArgs: &api.SubtaskCommonArgs{
			SubTaskContext: taskCtx,
			Table:          RAW_INCIDENTS_TABLE,
			Params:         data.Options.GetParams(),
		},
		Input: func(stateManager *api.SubtaskStateManager) (dal.Rows, errors.Error) {
			clauses := []dal.Clause{
				dal.From(&models.Incident{}),
				dal.Where("connection_id = ? AND business_service_id = ?", data.Options.ConnectionId, data.Options.ServiceId),
			}
			if stateManager.IsIncremental() {
				if since := stateManager.GetSince(); since != nil {
					clauses = append(clauses, dal.Where("updated_at >= ?", since))
				}
			}
			return db.Cursor(clauses...)
		},
		BeforeConvert: func(incident *models.Incident, stateManager *api.SubtaskStateManager) errors.Error {
			// the assignee may have changed, drop the previous one
			if stateManager.IsIncremental() {
				return db.Delete(&ticket.IssueAssignee{}, dal.Where("issue_id = ?", issueIdGen.Generate(incident.ConnectionId, incident.SysId)))
			}
			return nil
		},
		Convert: func(incident *models.Incident) ([]any, errors.Error) {
			issue, known := ConvertIncident(incident, issueIdGen.Generate(incident.ConnectionId, incident.SysId))
			if !known {
				logger.Warn(nil, "incident %s has the unknown state %q (%s), mapped to %s", incident.Number, incident.State, incident.StateName, issue.Status)
			}
			result := []any{issue, &ticket.BoardIssue{BoardId: boardId, IssueId: issue.Id}}
			if incident.AssignedToId != "" {
				result = append(result, &ticket.IssueAssignee{
					IssueId:      issue.Id,
					AssigneeId:   incident.AssignedToId,
					AssigneeName: incident.AssignedToName,
				})
			}
			return result, nil
		},
	})
	if err != nil {
		return err
	}
	return converter.Execute()
}

// ConvertIncident maps a tool layer incident to a domain layer issue of type INCIDENT,
// known is false when the state is not one of ServiceNow's default incident states
func ConvertIncident(incident *models.Incident, issueId string) (issue *ticket.Issue, known bool) {
	status, known := mapState(incident)
	createdDate := incident.OpenedAt
	if createdDate == nil {
		createdDate = &incident.SysCreatedOn
	}
	updatedDate := incident.SysUpdatedOn
	issue = &ticket.Issue{
		DomainEntity:   domainlayer.DomainEntity{Id: issueId},
		Url:            incident.Url,
		IssueKey:       incident.Number,
		Title:          incident.ShortDescription,
		Description:    incident.Description,
		Type:           ticket.INCIDENT,
		OriginalType:   "incident",
		Status:         status,
		OriginalStatus: incident.StateName,
		CreatedDate:    createdDate,
		UpdatedDate:    &updatedDate,
		Priority:       incident.PriorityName,
		Urgency:        incident.UrgencyName,
		Severity:       incident.SeverityName,
		Component:      incident.CmdbCiName,
		CreatorId:      incident.OpenedById,
		CreatorName:    incident.OpenedByName,
		AssigneeId:     incident.AssignedToId,
		AssigneeName:   incident.AssignedToName,
	}
	if status == ticket.DONE {
		issue.ResolutionDate = resolutionDate(incident)
		if issue.ResolutionDate != nil && !issue.ResolutionDate.Before(*createdDate) {
			minutes := uint(issue.ResolutionDate.Sub(*createdDate).Minutes())
			issue.LeadTimeMinutes = &minutes
		}
	}
	return issue, known
}

func mapState(incident *models.Incident) (status string, known bool) {
	switch incident.State {
	case stateNew:
		return ticket.TODO, true
	case stateInProgress, stateOnHold:
		return ticket.IN_PROGRESS, true
	case stateResolved, stateClosed, stateCanceled:
		return ticket.DONE, true
	}
	// a custom state: trust the timestamps ServiceNow sets on resolution
	if incident.ResolvedAt != nil || incident.ClosedAt != nil {
		return ticket.DONE, false
	}
	return ticket.IN_PROGRESS, false
}

// resolutionDate is when service was restored: resolved_at, which ServiceNow sets when
// the incident moves to Resolved. Incidents closed or canceled without being resolved
// first only have closed_at, and as a last resort the update time is used.
func resolutionDate(incident *models.Incident) *time.Time {
	switch {
	case incident.ResolvedAt != nil:
		return incident.ResolvedAt
	case incident.ClosedAt != nil:
		return incident.ClosedAt
	default:
		updated := incident.SysUpdatedOn
		return &updated
	}
}
