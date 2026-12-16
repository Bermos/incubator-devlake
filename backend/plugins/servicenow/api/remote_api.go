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
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/models/common"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	dsmodels "github.com/apache/devlake/helpers/pluginhelper/api/models"
	"github.com/apache/devlake/plugins/servicenow/models"
)

const remoteScopesPageSize = 100

type ServiceNowRemotePagination struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type serviceRecord struct {
	SysId        string `json:"sys_id"`
	Name         string `json:"name"`
	SysClassName string `json:"sys_class_name"`
}

// queryServices lists business services (cmdb_ci_service and its child classes),
// ordered by name. A CMDB can hold thousands of services, so this is paged and
// searched on the server.
func queryServices(apiClient plugin.ApiClient, search string, offset int, limit int) (
	children []dsmodels.DsRemoteApiScopeListEntry[models.Service], total int, err errors.Error,
) {
	sysparmQuery := "ORDERBYname"
	// "^" separates the conditions of an encoded query and cannot be escaped
	if search = strings.TrimSpace(strings.ReplaceAll(search, "^", "")); search != "" {
		sysparmQuery = "nameLIKE" + search + "^" + sysparmQuery
	}
	query := url.Values{}
	query.Set("sysparm_query", sysparmQuery)
	query.Set("sysparm_fields", "sys_id,name,sys_class_name")
	query.Set("sysparm_limit", strconv.Itoa(limit))
	query.Set("sysparm_offset", strconv.Itoa(offset))
	res, err := apiClient.Get("api/now/table/cmdb_ci_service", query, nil)
	if err != nil {
		return nil, 0, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, 0, errors.HttpStatus(res.StatusCode).New("failed to list ServiceNow business services")
	}
	total, convErr := strconv.Atoi(res.Header.Get("X-Total-Count"))
	if convErr != nil {
		total = -1
	}
	var body struct {
		Result []serviceRecord `json:"result"`
	}
	if err = api.UnmarshalResponse(res, &body); err != nil {
		return nil, 0, err
	}
	for _, record := range body.Result {
		children = append(children, dsmodels.DsRemoteApiScopeListEntry[models.Service]{
			Type:     api.RAS_ENTRY_TYPE_SCOPE,
			Id:       record.SysId,
			Name:     record.Name,
			FullName: record.Name,
			Data: &models.Service{
				Scope:     common.Scope{},
				Id:        record.SysId,
				Name:      record.Name,
				ClassName: record.SysClassName,
			},
		})
	}
	return children, total, nil
}

func listServiceNowRemoteScopes(
	_ *models.ServiceNowConnection,
	apiClient plugin.ApiClient,
	_ string,
	page ServiceNowRemotePagination,
) (
	[]dsmodels.DsRemoteApiScopeListEntry[models.Service],
	*ServiceNowRemotePagination,
	errors.Error,
) {
	if page.Limit <= 0 {
		page.Limit = remoteScopesPageSize
	}
	children, _, err := queryServices(apiClient, "", page.Offset, page.Limit)
	if err != nil {
		return nil, nil, err
	}
	var nextPage *ServiceNowRemotePagination
	if len(children) == page.Limit {
		nextPage = &ServiceNowRemotePagination{Offset: page.Offset + page.Limit, Limit: page.Limit}
	}
	return children, nextPage, nil
}

func searchServiceNowRemoteScopes(
	apiClient plugin.ApiClient,
	params *dsmodels.DsRemoteApiScopeSearchParams,
) ([]dsmodels.DsRemoteApiScopeListEntry[models.Service], int, errors.Error) {
	pageSize := params.PageSize
	if pageSize <= 0 {
		pageSize = remoteScopesPageSize
	}
	page := params.Page
	if page <= 0 {
		page = 1
	}
	return queryServices(apiClient, params.Search, (page-1)*pageSize, pageSize)
}

// RemoteScopes list all available scopes (business services) for this connection
// @Summary list all available scopes (business services) for this connection
// @Description list all available scopes (business services) for this connection
// @Tags plugins/servicenow
// @Accept application/json
// @Param connectionId path int false "connection ID"
// @Param groupId query string false "group ID"
// @Param pageToken query string false "page Token"
// @Success 200  {object} dsmodels.DsRemoteApiScopeList[models.Service]
// @Failure 400  {object} shared.ApiBody "Bad Request"
// @Failure 500  {object} shared.ApiBody "Internal Error"
// @Router /plugins/servicenow/connections/{connectionId}/remote-scopes [GET]
func RemoteScopes(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return raScopeList.Get(input)
}

// SearchRemoteScopes searches business services by name
// @Summary searches business services by name
// @Description searches business services by name
// @Tags plugins/servicenow
// @Accept application/json
// @Param connectionId path int false "connection ID"
// @Param search query string false "search"
// @Param page query int false "page number"
// @Param pageSize query int false "page size per page"
// @Success 200  {object} dsmodels.DsRemoteApiScopeList[models.Service]
// @Failure 400  {object} shared.ApiBody "Bad Request"
// @Failure 500  {object} shared.ApiBody "Internal Error"
// @Router /plugins/servicenow/connections/{connectionId}/search-remote-scopes [GET]
func SearchRemoteScopes(input *plugin.ApiResourceInput) (*plugin.ApiResourceOutput, errors.Error) {
	return raScopeSearch.Get(input)
}
