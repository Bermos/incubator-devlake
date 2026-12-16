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
	"github.com/apache/devlake/core/models/common"
	"github.com/apache/devlake/core/plugin"
)

// ServiceNowParams identifies the raw data of one scope
type ServiceNowParams struct {
	ConnectionId uint64
	ScopeId      string
}

// Service is a ServiceNow business service (a record of cmdb_ci_service or one of its
// child classes, such as cmdb_ci_service_business). Incidents reference it through
// their business_service field.
type Service struct {
	common.Scope `mapstructure:",squash"`
	Id           string `json:"id" mapstructure:"id" gorm:"primaryKey;type:varchar(32)"`
	Name         string `json:"name" mapstructure:"name" gorm:"type:varchar(255)"`
	ClassName    string `json:"className" mapstructure:"className" gorm:"type:varchar(80)"`
}

func (s Service) ScopeId() string {
	return s.Id
}

func (s Service) ScopeName() string {
	return s.Name
}

func (s Service) ScopeFullName() string {
	return s.Name
}

func (s Service) ScopeParams() interface{} {
	return &ServiceNowParams{
		ConnectionId: s.ConnectionId,
		ScopeId:      s.Id,
	}
}

func (Service) TableName() string {
	return "_tool_servicenow_services"
}

var _ plugin.ToolLayerScope = (*Service)(nil)
