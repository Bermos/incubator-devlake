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
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/apache/devlake/plugins/servicenow/models/raw"
)

const RAW_INCIDENTS_TABLE = "servicenow_incidents"

const (
	incidentsPageSize = 500
	// ServiceNow interprets date-time literals in an encoded query in the time zone of
	// the requesting user, not in UTC, and the Table API offers no portable way to pass
	// a UTC literal. Starting the incremental window this much earlier covers every time
	// zone offset (-12h..+14h); incidents seen twice are simply updated again.
	incrementalOverlap = 24 * time.Hour
	snowDateTimeLayout = "2006-01-02 15:04:05"
)

var _ plugin.SubTaskEntryPoint = CollectIncidents

var CollectIncidentsMeta = plugin.SubTaskMeta{
	Name:             "collectIncidents",
	EntryPoint:       CollectIncidents,
	EnabledByDefault: true,
	Description:      "Collect the incidents of a business service from the ServiceNow Table API",
	DomainTypes:      []string{plugin.DOMAIN_TYPE_TICKET},
	ProductTables:    []string{RAW_INCIDENTS_TABLE},
}

// CollectIncidents collects the incidents whose business_service is the scope's
// service. The first run collects all of them, later runs only those updated since the
// previous successful run (sys_updated_on), see api.StatefulApiCollector.
func CollectIncidents(taskCtx plugin.SubTaskContext) errors.Error {
	data := taskCtx.GetData().(*ServiceNowTaskData)
	collector, err := api.NewStatefulApiCollector(api.RawDataSubTaskArgs{
		Ctx:     taskCtx,
		Options: data.Options,
		Table:   RAW_INCIDENTS_TABLE,
	})
	if err != nil {
		return err
	}
	extraQuery := ""
	if data.Options.ScopeConfig != nil {
		extraQuery = data.Options.ScopeConfig.ExtraQuery
	}
	sysparmQuery := BuildIncidentQuery(data.Options.ServiceId, extraQuery, collector.GetSince())
	taskCtx.GetLogger().Info("collecting incidents with sysparm_query=%s", sysparmQuery)

	err = collector.InitCollector(api.ApiCollectorArgs{
		ApiClient:   data.Client,
		PageSize:    incidentsPageSize,
		UrlTemplate: "api/now/table/incident",
		Query: func(reqData *api.RequestData) (url.Values, errors.Error) {
			query := url.Values{}
			query.Set("sysparm_query", sysparmQuery)
			query.Set("sysparm_fields", raw.IncidentFields)
			query.Set("sysparm_display_value", "all")
			query.Set("sysparm_exclude_reference_link", "true")
			query.Set("sysparm_limit", strconv.Itoa(reqData.Pager.Size))
			query.Set("sysparm_offset", strconv.Itoa(reqData.Pager.Skip))
			return query, nil
		},
		GetTotalPages:  GetTotalPagesFromHeader,
		ResponseParser: ParseTableApiResult,
	})
	if err != nil {
		return err
	}
	return collector.Execute()
}

// BuildIncidentQuery builds the encoded query of the incident collector. Records are
// ordered by creation time (and sys_id to break ties) rather than by sys_updated_on, so
// that a record updated during the collection does not move to another page.
func BuildIncidentQuery(serviceId string, extraQuery string, since *time.Time) string {
	parts := []string{"business_service=" + serviceId}
	if extraQuery = strings.Trim(strings.TrimSpace(extraQuery), "^"); extraQuery != "" {
		parts = append(parts, extraQuery)
	}
	if since != nil {
		parts = append(parts, "sys_updated_on>="+since.UTC().Add(-incrementalOverlap).Format(snowDateTimeLayout))
	}
	parts = append(parts, "ORDERBYsys_created_on", "ORDERBYsys_id")
	return strings.Join(parts, "^")
}

// GetTotalPagesFromHeader reads the X-Total-Count header that the Table API returns
// with every list response
func GetTotalPagesFromHeader(res *http.Response, args *api.ApiCollectorArgs) (int, errors.Error) {
	total, err := strconv.Atoi(res.Header.Get("X-Total-Count"))
	if err != nil {
		return 0, errors.Default.Wrap(err, fmt.Sprintf("invalid X-Total-Count header %q", res.Header.Get("X-Total-Count")))
	}
	return int(math.Ceil(float64(total) / float64(args.PageSize))), nil
}

// ParseTableApiResult returns the records of a Table API list response
func ParseTableApiResult(res *http.Response) ([]json.RawMessage, errors.Error) {
	var body struct {
		Result []json.RawMessage `json:"result"`
	}
	if err := api.UnmarshalResponse(res, &body); err != nil {
		return nil, err
	}
	return body.Result, nil
}
