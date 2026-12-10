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
	"bytes"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/plugin"
	dsmodels "github.com/apache/devlake/helpers/pluginhelper/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeApiClient answers Get with a fixed response and records the request
type fakeApiClient struct {
	plugin.ApiClient
	body  string
	total string
	path  string
	query url.Values
}

func (c *fakeApiClient) Get(path string, query url.Values, _ http.Header) (*http.Response, errors.Error) {
	c.path, c.query = path, query
	header := http.Header{}
	if c.total != "" {
		header.Set("X-Total-Count", c.total)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(bytes.NewBufferString(c.body))}, nil
}

const twoServices = `{"result":[
	{"sys_id":"27d32778c0a8000b00db970eeaa60f16","name":"Webshop [P1]","sys_class_name":"cmdb_ci_service_business"},
	{"sys_id":"27d3f35cc0a8000b001df42d019a418f","name":"Payments","sys_class_name":"cmdb_ci_service"}
]}`

func TestListRemoteScopes_PagesByOffset(t *testing.T) {
	client := &fakeApiClient{body: twoServices, total: "4"}
	children, next, err := listServiceNowRemoteScopes(nil, client, "", ServiceNowRemotePagination{Offset: 0, Limit: 2})
	require.Nil(t, err)
	require.Len(t, children, 2)
	assert.Equal(t, "api/now/table/cmdb_ci_service", client.path)
	assert.Equal(t, "ORDERBYname", client.query.Get("sysparm_query"))
	assert.Equal(t, "0", client.query.Get("sysparm_offset"))
	assert.Equal(t, "27d32778c0a8000b00db970eeaa60f16", children[0].Id)
	assert.Equal(t, "Webshop [P1]", children[0].Name)
	assert.Equal(t, "cmdb_ci_service_business", children[0].Data.ClassName)
	require.NotNil(t, next)
	assert.Equal(t, ServiceNowRemotePagination{Offset: 2, Limit: 2}, *next)

	// a short page is the last one
	_, next, err = listServiceNowRemoteScopes(nil, client, "", ServiceNowRemotePagination{Offset: 2, Limit: 100})
	require.Nil(t, err)
	assert.Nil(t, next)
	assert.Equal(t, "100", client.query.Get("sysparm_limit"))
}

func TestSearchRemoteScopes_SearchesByNameOnServer(t *testing.T) {
	client := &fakeApiClient{body: twoServices, total: "42"}
	children, total, err := searchServiceNowRemoteScopes(client, &dsmodels.DsRemoteApiScopeSearchParams{Search: "web^shop", Page: 3, PageSize: 20})
	require.Nil(t, err)
	assert.Len(t, children, 2)
	assert.Equal(t, 42, total)
	assert.Equal(t, "nameLIKEwebshop^ORDERBYname", client.query.Get("sysparm_query"), "^ cannot be escaped and is dropped")
	assert.Equal(t, "40", client.query.Get("sysparm_offset"))
	assert.Equal(t, "20", client.query.Get("sysparm_limit"))
}

func TestSearchRemoteScopes_UnknownTotal(t *testing.T) {
	_, total, err := searchServiceNowRemoteScopes(&fakeApiClient{body: `{"result":[]}`}, &dsmodels.DsRemoteApiScopeSearchParams{Search: "x"})
	require.Nil(t, err)
	assert.Equal(t, -1, total)
}
