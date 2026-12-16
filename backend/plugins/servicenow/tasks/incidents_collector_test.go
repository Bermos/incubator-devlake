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
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildIncidentQuery_FullCollection(t *testing.T) {
	assert.Equal(t,
		"business_service=abc^ORDERBYsys_created_on^ORDERBYsys_id",
		BuildIncidentQuery("abc", "", nil))
}

func TestBuildIncidentQuery_ExtraQueryIsTrimmedAndAnded(t *testing.T) {
	assert.Equal(t,
		"business_service=abc^priority<=2^ORstate=7^ORDERBYsys_created_on^ORDERBYsys_id",
		BuildIncidentQuery("abc", " ^priority<=2^ORstate=7^ ", nil))
}

func TestBuildIncidentQuery_IncrementalStartsOneDayEarlierInUtc(t *testing.T) {
	since := time.Date(2026, 3, 2, 10, 30, 0, 0, time.FixedZone("CET", 3600))
	assert.Equal(t,
		"business_service=abc^state!=8^sys_updated_on>=2026-03-01 09:30:00^ORDERBYsys_created_on^ORDERBYsys_id",
		BuildIncidentQuery("abc", "state!=8", &since))
}

func TestValidateExtraQuery(t *testing.T) {
	for _, ok := range []string{"", "priority<=2", "state=6^ORstate=7", "short_descriptionLIKEnq"} {
		assert.Nil(t, ValidateExtraQuery(ok), ok)
	}
	for _, bad := range []string{"priority=1^NQstate=1", "NQstate=1", "priority=1^nqstate=1", "priority=1^ORDERBYDESCnumber"} {
		assert.NotNil(t, ValidateExtraQuery(bad), bad)
	}
}

func TestGetTotalPagesFromHeader(t *testing.T) {
	args := &api.ApiCollectorArgs{PageSize: 500}
	for header, want := range map[string]int{"0": 0, "1": 1, "500": 1, "501": 2, "1234": 3} {
		res := &http.Response{Header: http.Header{"X-Total-Count": []string{header}}}
		pages, err := GetTotalPagesFromHeader(res, args)
		require.Nil(t, err)
		assert.Equal(t, want, pages, header)
	}
	_, err := GetTotalPagesFromHeader(&http.Response{Header: http.Header{}}, args)
	assert.NotNil(t, err)
}

func TestParseTableApiResult(t *testing.T) {
	res := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewBufferString(`{"result":[{"sys_id":{"value":"a"}},{"sys_id":{"value":"b"}}]}`)),
	}
	records, err := ParseTableApiResult(res)
	require.Nil(t, err)
	require.Len(t, records, 2)
	assert.JSONEq(t, `{"sys_id":{"value":"b"}}`, string(records[1]))
}
