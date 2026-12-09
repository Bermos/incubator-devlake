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

package raw

// Field is one field of a record returned by the Table API with
// sysparm_display_value=all: the stored value (for reference fields the sys_id of the
// referenced record, for date-times UTC in "2006-01-02 15:04:05") and its display value
// (the label of a choice, or the display name of the referenced record).
type Field struct {
	Value        string `json:"value"`
	DisplayValue string `json:"display_value"`
}

// Incident is the subset of the incident table that the plugin requests via sysparm_fields
type Incident struct {
	SysId            Field `json:"sys_id"`
	Number           Field `json:"number"`
	ShortDescription Field `json:"short_description"`
	Description      Field `json:"description"`
	State            Field `json:"state"`
	Priority         Field `json:"priority"`
	Urgency          Field `json:"urgency"`
	Impact           Field `json:"impact"`
	Severity         Field `json:"severity"`
	Category         Field `json:"category"`
	BusinessService  Field `json:"business_service"`
	CmdbCi           Field `json:"cmdb_ci"`
	AssignmentGroup  Field `json:"assignment_group"`
	AssignedTo       Field `json:"assigned_to"`
	OpenedBy         Field `json:"opened_by"`
	OpenedAt         Field `json:"opened_at"`
	ResolvedAt       Field `json:"resolved_at"`
	ClosedAt         Field `json:"closed_at"`
	SysCreatedOn     Field `json:"sys_created_on"`
	SysUpdatedOn     Field `json:"sys_updated_on"`
}

// IncidentFields is the value of sysparm_fields for the incident collector
const IncidentFields = "sys_id,number,short_description,description,state,priority,urgency,impact,severity," +
	"category,business_service,cmdb_ci,assignment_group,assigned_to,opened_by,opened_at,resolved_at,closed_at," +
	"sys_created_on,sys_updated_on"
