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

package e2e

import (
	"testing"

	"github.com/apache/devlake/core/models/common"
	"github.com/apache/devlake/core/models/domainlayer/ticket"
	"github.com/apache/devlake/helpers/e2ehelper"
	"github.com/apache/devlake/plugins/servicenow/impl"
	"github.com/apache/devlake/plugins/servicenow/models"
	"github.com/apache/devlake/plugins/servicenow/tasks"
	"github.com/stretchr/testify/require"
)

func TestServiceNowIncidentDataFlow(t *testing.T) {
	var plugin impl.ServiceNow
	dataflowTester := e2ehelper.NewDataFlowTester(t, "servicenow", plugin)
	taskData := &tasks.ServiceNowTaskData{
		Options: &tasks.ServiceNowOptions{
			ConnectionId: 1,
			ServiceId:    "27d32778c0a8000b00db970eeaa60f16",
			ScopeConfig:  &models.ServiceNowScopeConfig{},
		},
		Endpoint: "https://example.service-now.com/",
	}

	dataflowTester.FlushTabler(&models.Service{})
	require.NoError(t, dataflowTester.Dal.CreateOrUpdate(&models.Service{
		Scope:     common.Scope{ConnectionId: 1},
		Id:        "27d32778c0a8000b00db970eeaa60f16",
		Name:      "Webshop [P1]",
		ClassName: "cmdb_ci_service_business",
	}))

	// the raw table holds two versions of INC0010002 (an incremental run collected it
	// again after it was resolved) and one incident of another business service
	dataflowTester.ImportCsvIntoRawTable("./raw_tables/_raw_servicenow_incidents.csv", "_raw_servicenow_incidents")

	dataflowTester.FlushTabler(&models.Incident{})
	dataflowTester.Subtask(tasks.ExtractIncidentsMeta, taskData)
	dataflowTester.VerifyTableWithOptions(models.Incident{}, e2ehelper.TableOptions{
		CSVRelPath:  "./snapshot_tables/_tool_servicenow_incidents.csv",
		IgnoreTypes: []interface{}{common.NoPKModel{}},
	})

	dataflowTester.FlushTabler(&ticket.Board{})
	dataflowTester.Subtask(tasks.ConvertServicesMeta, taskData)
	dataflowTester.VerifyTableWithOptions(ticket.Board{}, e2ehelper.TableOptions{
		CSVRelPath:  "./snapshot_tables/boards.csv",
		IgnoreTypes: []interface{}{common.NoPKModel{}},
	})

	dataflowTester.FlushTabler(&ticket.Issue{})
	dataflowTester.FlushTabler(&ticket.BoardIssue{})
	dataflowTester.FlushTabler(&ticket.IssueAssignee{})
	dataflowTester.Subtask(tasks.ConvertIncidentsMeta, taskData)
	dataflowTester.VerifyTableWithOptions(ticket.Issue{}, e2ehelper.TableOptions{
		CSVRelPath:  "./snapshot_tables/issues.csv",
		IgnoreTypes: []interface{}{common.NoPKModel{}},
	})
	dataflowTester.VerifyTableWithOptions(ticket.BoardIssue{}, e2ehelper.TableOptions{
		CSVRelPath:  "./snapshot_tables/board_issues.csv",
		IgnoreTypes: []interface{}{common.NoPKModel{}},
	})
	dataflowTester.VerifyTableWithOptions(ticket.IssueAssignee{}, e2ehelper.TableOptions{
		CSVRelPath:  "./snapshot_tables/issue_assignees.csv",
		IgnoreTypes: []interface{}{common.NoPKModel{}},
	})
}
