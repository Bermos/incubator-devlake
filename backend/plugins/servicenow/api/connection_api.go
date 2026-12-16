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

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/models"
)

// testConnection checks that the credentials work and that the user may read the two
// tables the plugin needs: cmdb_ci_service (scopes) and incident (data)
func testConnection(ctx context.Context, connection models.ServiceNowConn) (*plugin.ApiResourceOutput, errors.Error) {
	if err := connection.ValidateConnection(vld); err != nil {
		return nil, err
	}
	apiClient, err := api.NewApiClientFromConnection(ctx, basicRes, &connection)
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"cmdb_ci_service", "incident"} {
		query := url.Values{}
		query.Set("sysparm_limit", "1")
		query.Set("sysparm_fields", "sys_id")
		res, err := apiClient.Get("api/now/table/"+table, query, nil)
		if err != nil {
			return nil, err
		}
		switch res.StatusCode {
		case http.StatusOK:
			continue
		case http.StatusUnauthorized:
			return nil, errors.HttpStatus(http.StatusBadRequest).New("ServiceNow rejected the credentials (401)")
		case http.StatusForbidden:
			return nil, errors.HttpStatus(http.StatusBadRequest).New(fmt.Sprintf("the user may not read the %s table (403), it needs read access to cmdb_ci_service and incident", table))
		default:
			return nil, errors.HttpStatus(res.StatusCode).New(fmt.Sprintf("unexpected status %d reading the %s table", res.StatusCode, table))
		}
	}
	return &plugin.ApiResourceOutput{Body: nil, Status: http.StatusOK}, nil
}

// TestConnection test servicenow connection
// @Summary test servicenow connection
// @Description Test ServiceNow Connection
// @Tags plugins/servicenow
// @Param body body models.ServiceNowConn true "json body"
// @Success 200  {object} shared.ApiBody "Success"
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/test [POST]
func TestConnection(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	var connection models.ServiceNowConn
	if err := api.Decode(input.Body, &connection, nil); err != nil {
		return nil, err
	}
	result, err := testConnection(context.TODO(), connection)
	if err != nil {
		return nil, plugin.WrapTestConnectionErrResp(basicRes, err)
	}
	return result, nil
}

// TestExistingConnection test servicenow connection
// @Summary test servicenow connection
// @Description Test ServiceNow Connection
// @Tags plugins/servicenow
// @Param connectionId path int true "connection ID"
// @Success 200  {object} shared.ApiBody "Success"
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/connections/{connectionId}/test [POST]
func TestExistingConnection(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	connection, err := dsHelper.ConnApi.GetMergedConnection(input)
	if err != nil {
		return nil, errors.BadInput.Wrap(err, "find connection from db")
	}
	if err := api.DecodeMapStruct(input.Body, connection, false); err != nil {
		return nil, err
	}
	result, err := testConnection(context.TODO(), connection.ServiceNowConn)
	if err != nil {
		return nil, plugin.WrapTestConnectionErrResp(basicRes, err)
	}
	return result, nil
}

// @Summary create servicenow connection
// @Description Create ServiceNow connection
// @Tags plugins/servicenow
// @Param body body models.ServiceNowConnection true "json body"
// @Success 200  {object} models.ServiceNowConnection
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/connections [POST]
func PostConnections(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return dsHelper.ConnApi.Post(input)
}

// @Summary patch servicenow connection
// @Description Patch ServiceNow connection
// @Tags plugins/servicenow
// @Param body body models.ServiceNowConnection true "json body"
// @Success 200  {object} models.ServiceNowConnection
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/connections/{connectionId} [PATCH]
func PatchConnection(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return dsHelper.ConnApi.Patch(input)
}

// @Summary delete servicenow connection
// @Description Delete ServiceNow connection
// @Tags plugins/servicenow
// @Success 200  {object} models.ServiceNowConnection
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 409  {object} services.BlueprintProjectPairs "References exist to this connection"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/connections/{connectionId} [DELETE]
func DeleteConnection(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return dsHelper.ConnApi.Delete(input)
}

// @Summary list servicenow connections
// @Description List ServiceNow connections
// @Tags plugins/servicenow
// @Success 200  {object} models.ServiceNowConnection
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/connections [GET]
func ListConnections(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return dsHelper.ConnApi.GetAll(input)
}

// @Summary get servicenow connection
// @Description Get ServiceNow connection
// @Tags plugins/servicenow
// @Success 200  {object} models.ServiceNowConnection
// @Failure 400  {string} errcode.Error "Bad Request"
// @Failure 500  {string} errcode.Error "Internal Error"
// @Router /plugins/servicenow/connections/{connectionId} [GET]
func GetConnection(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return dsHelper.ConnApi.GetDetail(input)
}
