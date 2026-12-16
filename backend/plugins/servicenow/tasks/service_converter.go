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
	"reflect"

	"github.com/apache/devlake/core/dal"
	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/models/domainlayer"
	"github.com/apache/devlake/core/models/domainlayer/didgen"
	"github.com/apache/devlake/core/models/domainlayer/ticket"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/models"
)

var _ plugin.SubTaskEntryPoint = ConvertServices

var ConvertServicesMeta = plugin.SubTaskMeta{
	Name:             "convertServices",
	EntryPoint:       ConvertServices,
	EnabledByDefault: true,
	Description:      "Convert the ServiceNow business service of the scope into a domain layer board",
	DomainTypes:      []string{plugin.DOMAIN_TYPE_TICKET},
	DependencyTables: []string{models.Service{}.TableName()},
	ProductTables:    []string{ticket.Board{}.TableName()},
}

func ConvertServices(taskCtx plugin.SubTaskContext) errors.Error {
	db := taskCtx.GetDal()
	data := taskCtx.GetData().(*ServiceNowTaskData)
	cursor, err := db.Cursor(
		dal.From(&models.Service{}),
		dal.Where("connection_id = ? AND id = ?", data.Options.ConnectionId, data.Options.ServiceId),
	)
	if err != nil {
		return err
	}
	defer cursor.Close()
	boardIdGen := didgen.NewDomainIdGenerator(&models.Service{})
	converter, err := api.NewDataConverter(api.DataConverterArgs{
		RawDataSubTaskArgs: api.RawDataSubTaskArgs{
			Ctx:     taskCtx,
			Options: data.Options,
			Table:   RAW_INCIDENTS_TABLE,
		},
		InputRowType: reflect.TypeOf(models.Service{}),
		Input:        cursor,
		Convert: func(inputRow interface{}) ([]interface{}, errors.Error) {
			service := inputRow.(*models.Service)
			className := service.ClassName
			if className == "" {
				className = "cmdb_ci_service"
			}
			return []interface{}{
				&ticket.Board{
					DomainEntity: domainlayer.DomainEntity{Id: boardIdGen.Generate(service.ConnectionId, service.Id)},
					Name:         service.Name,
					Url:          data.Endpoint + className + ".do?sys_id=" + service.Id,
					Type:         "ServiceNow business service",
				},
			}, nil
		},
	})
	if err != nil {
		return err
	}
	return converter.Execute()
}
