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
	"strings"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/models"
)

// ServiceNowOptions are the options of a servicenow task, one task per business service
type ServiceNowOptions struct {
	ConnectionId  uint64                        `json:"connectionId" mapstructure:"connectionId,omitempty"`
	ServiceId     string                        `json:"serviceId" mapstructure:"serviceId,omitempty"`
	ScopeConfigId uint64                        `json:"scopeConfigId,omitempty" mapstructure:"scopeConfigId,omitempty"`
	ScopeConfig   *models.ServiceNowScopeConfig `json:"scopeConfig,omitempty" mapstructure:"scopeConfig,omitempty"`
}

// ServiceNowTaskData is shared by the subtasks of a task
type ServiceNowTaskData struct {
	Options *ServiceNowOptions
	Client  api.RateLimitedApiClient
	// Endpoint is the instance URL, ending with "/", used to build links to incidents
	Endpoint string
}

func (o *ServiceNowOptions) GetParams() any {
	return models.ServiceNowParams{
		ConnectionId: o.ConnectionId,
		ScopeId:      o.ServiceId,
	}
}

// DecodeAndValidateTaskOptions decodes the task options and checks the required ones
func DecodeAndValidateTaskOptions(options map[string]interface{}) (*ServiceNowOptions, errors.Error) {
	var op ServiceNowOptions
	if err := api.Decode(options, &op, nil); err != nil {
		return nil, err
	}
	if op.ConnectionId == 0 {
		return nil, errors.BadInput.New("connectionId is invalid")
	}
	if op.ServiceId == "" {
		return nil, errors.BadInput.New("serviceId is required")
	}
	if op.ScopeConfig != nil {
		if err := ValidateExtraQuery(op.ScopeConfig.ExtraQuery); err != nil {
			return nil, err
		}
	}
	return &op, nil
}

// ValidateExtraQuery rejects encoded queries that could widen the incident query beyond
// the business service of the scope. "^NQ" starts a new, ORed query in ServiceNow, so
// "business_service=X^priority=1^NQstate=1" would return every new incident of the
// instance. "^OR" binds tighter than "^" and is safe.
func ValidateExtraQuery(extraQuery string) errors.Error {
	if strings.Contains(strings.ToUpper(extraQuery), "^NQ") || strings.HasPrefix(strings.ToUpper(extraQuery), "NQ") {
		return errors.BadInput.New("the extra query must not contain ^NQ (a new query would bypass the business service filter)")
	}
	if strings.Contains(strings.ToUpper(extraQuery), "ORDERBY") {
		return errors.BadInput.New("the extra query must not contain ORDERBY, the collector sets the order itself")
	}
	return nil
}
