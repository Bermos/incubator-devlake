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

package impl

import (
	"github.com/apache/devlake/core/context"
	"github.com/apache/devlake/core/dal"
	"github.com/apache/devlake/core/errors"
	coreModels "github.com/apache/devlake/core/models"
	"github.com/apache/devlake/core/plugin"
	helper "github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/api"
	"github.com/apache/devlake/plugins/servicenow/models"
	"github.com/apache/devlake/plugins/servicenow/models/migrationscripts"
	"github.com/apache/devlake/plugins/servicenow/tasks"
)

// make sure interface is implemented
var _ interface {
	plugin.PluginMeta
	plugin.PluginInit
	plugin.PluginTask
	plugin.PluginApi
	plugin.PluginModel
	plugin.PluginSource
	plugin.DataSourcePluginBlueprintV200
	plugin.PluginMigration
} = (*ServiceNow)(nil)

type ServiceNow struct{}

func (p ServiceNow) Description() string {
	return "Collect incidents from ServiceNow"
}

func (p ServiceNow) Name() string {
	return "servicenow"
}

func (p ServiceNow) Init(basicRes context.BasicRes) errors.Error {
	api.Init(basicRes, p)
	return nil
}

func (p ServiceNow) Connection() dal.Tabler {
	return &models.ServiceNowConnection{}
}

func (p ServiceNow) Scope() plugin.ToolLayerScope {
	return &models.Service{}
}

func (p ServiceNow) ScopeConfig() dal.Tabler {
	return &models.ServiceNowScopeConfig{}
}

func (p ServiceNow) GetTablesInfo() []dal.Tabler {
	return []dal.Tabler{
		&models.ServiceNowConnection{},
		&models.Service{},
		&models.ServiceNowScopeConfig{},
		&models.Incident{},
	}
}

func (p ServiceNow) SubTaskMetas() []plugin.SubTaskMeta {
	return []plugin.SubTaskMeta{
		tasks.CollectIncidentsMeta,
		tasks.ExtractIncidentsMeta,
		tasks.ConvertServicesMeta,
		tasks.ConvertIncidentsMeta,
	}
}

func (p ServiceNow) PrepareTaskData(taskCtx plugin.TaskContext, options map[string]interface{}) (interface{}, errors.Error) {
	op, err := tasks.DecodeAndValidateTaskOptions(options)
	if err != nil {
		return nil, err
	}
	connection := &models.ServiceNowConnection{}
	err = helper.NewConnectionHelper(taskCtx, nil, p.Name()).FirstById(connection, op.ConnectionId)
	if err != nil {
		return nil, errors.Default.Wrap(err, "unable to get the ServiceNow connection")
	}
	if err := loadScopeConfig(taskCtx.GetDal(), op); err != nil {
		return nil, err
	}
	client, err := helper.NewApiClientFromConnection(taskCtx.GetContext(), taskCtx, connection)
	if err != nil {
		return nil, err
	}
	// requests per hour from the connection, or API_REQUESTS_PER_HOUR (default 18000) when unset
	asyncClient, err := helper.CreateAsyncApiClient(taskCtx, client, &helper.ApiRateLimitCalculator{
		UserRateLimitPerHour: connection.RateLimitPerHour,
	})
	if err != nil {
		return nil, err
	}
	return &tasks.ServiceNowTaskData{
		Options:  op,
		Client:   asyncClient,
		Endpoint: connection.GetEndpoint(),
	}, nil
}

// loadScopeConfig fills op.ScopeConfig from the scope config of the scope, when the
// pipeline did not pass one
func loadScopeConfig(db dal.Dal, op *tasks.ServiceNowOptions) errors.Error {
	if op.ScopeConfig != nil {
		return nil
	}
	if op.ScopeConfigId == 0 {
		scope := &models.Service{}
		err := db.First(scope, dal.Where("connection_id = ? AND id = ?", op.ConnectionId, op.ServiceId))
		if err != nil && !db.IsErrorNotFound(err) {
			return errors.Default.Wrap(err, "unable to get the ServiceNow business service")
		}
		op.ScopeConfigId = scope.ScopeConfigId
	}
	scopeConfig := &models.ServiceNowScopeConfig{}
	if op.ScopeConfigId != 0 {
		if err := db.First(scopeConfig, dal.Where("id = ?", op.ScopeConfigId)); err != nil && !db.IsErrorNotFound(err) {
			return errors.Default.Wrap(err, "unable to get the ServiceNow scope config")
		}
	}
	op.ScopeConfig = scopeConfig
	return tasks.ValidateExtraQuery(scopeConfig.ExtraQuery)
}

// RootPkgPath information lost when compiled as plugin(.so)
func (p ServiceNow) RootPkgPath() string {
	return "github.com/apache/devlake/plugins/servicenow"
}

func (p ServiceNow) MigrationScripts() []plugin.MigrationScript {
	return migrationscripts.All()
}

func (p ServiceNow) ApiResources() map[string]map[string]plugin.ApiResourceHandler {
	return map[string]map[string]plugin.ApiResourceHandler{
		"test": {
			"POST": api.TestConnection,
		},
		"connections": {
			"POST": api.PostConnections,
			"GET":  api.ListConnections,
		},
		"connections/:connectionId": {
			"GET":    api.GetConnection,
			"PATCH":  api.PatchConnection,
			"DELETE": api.DeleteConnection,
		},
		"connections/:connectionId/test": {
			"POST": api.TestExistingConnection,
		},
		"connections/:connectionId/remote-scopes": {
			"GET": api.RemoteScopes,
		},
		"connections/:connectionId/search-remote-scopes": {
			"GET": api.SearchRemoteScopes,
		},
		"connections/:connectionId/scopes": {
			"GET": api.GetScopeList,
			"PUT": api.PutScopes,
		},
		"connections/:connectionId/scopes/:scopeId": {
			"GET":    api.GetScope,
			"PATCH":  api.PatchScope,
			"DELETE": api.DeleteScope,
		},
		"connections/:connectionId/scopes/:scopeId/latest-sync-state": {
			"GET": api.GetScopeLatestSyncState,
		},
		"connections/:connectionId/scope-configs": {
			"POST": api.CreateScopeConfig,
			"GET":  api.GetScopeConfigList,
		},
		"connections/:connectionId/scope-configs/:scopeConfigId": {
			"PATCH":  api.UpdateScopeConfig,
			"GET":    api.GetScopeConfig,
			"DELETE": api.DeleteScopeConfig,
		},
		"scope-config/:scopeConfigId/projects": {
			"GET": api.GetProjectsByScopeConfig,
		},
	}
}

func (p ServiceNow) MakeDataSourcePipelinePlanV200(
	connectionId uint64,
	scopes []*coreModels.BlueprintScope,
) (coreModels.PipelinePlan, []plugin.Scope, errors.Error) {
	return api.MakeDataSourcePipelinePlanV200(p.SubTaskMetas(), connectionId, scopes)
}
