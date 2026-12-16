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

package models

import (
	"time"

	"github.com/apache/devlake/core/models/common"
)

// Incident is a ServiceNow incident (table "incident"). Choice fields keep both the
// stored value and its label, reference fields keep both the sys_id and the display value.
type Incident struct {
	common.NoPKModel
	ConnectionId uint64 `gorm:"primaryKey"`
	SysId        string `gorm:"primaryKey;type:varchar(32)"`
	Number       string `gorm:"type:varchar(40);index"`
	Url          string `gorm:"type:varchar(255)"`

	ShortDescription string `gorm:"type:varchar(255)"`
	Description      string `gorm:"type:text"`

	State        string `gorm:"type:varchar(20)"`
	StateName    string `gorm:"type:varchar(100)"`
	Priority     string `gorm:"type:varchar(20)"`
	PriorityName string `gorm:"type:varchar(100)"`
	Urgency      string `gorm:"type:varchar(20)"`
	UrgencyName  string `gorm:"type:varchar(100)"`
	Impact       string `gorm:"type:varchar(20)"`
	ImpactName   string `gorm:"type:varchar(100)"`
	Severity     string `gorm:"type:varchar(20)"`
	SeverityName string `gorm:"type:varchar(100)"`
	Category     string `gorm:"type:varchar(100)"`

	BusinessServiceId   string `gorm:"type:varchar(32);index"`
	BusinessServiceName string `gorm:"type:varchar(255)"`
	CmdbCiId            string `gorm:"type:varchar(32)"`
	CmdbCiName          string `gorm:"type:varchar(255)"`
	AssignmentGroupId   string `gorm:"type:varchar(32)"`
	AssignmentGroupName string `gorm:"type:varchar(255)"`
	AssignedToId        string `gorm:"type:varchar(32)"`
	AssignedToName      string `gorm:"type:varchar(255)"`
	OpenedById          string `gorm:"type:varchar(32)"`
	OpenedByName        string `gorm:"type:varchar(255)"`

	OpenedAt     *time.Time
	ResolvedAt   *time.Time
	ClosedAt     *time.Time
	SysCreatedOn time.Time
	SysUpdatedOn time.Time
}

func (Incident) TableName() string {
	return "_tool_servicenow_incidents"
}
