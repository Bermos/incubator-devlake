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

package services

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/apache/devlake/core/dal"
	"github.com/apache/devlake/core/models"
	"github.com/apache/devlake/impls/dalgorm"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// These tests need a real, disposable database: they create and truncate the
// blueprint tables. Unset DSNs keep ordinary unit-test runs independent of
// database servers.
func forEachTestDatabase(t *testing.T, run func(t *testing.T, db dal.Dal)) {
	for _, driver := range []string{"mysql", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			env := "DEVLAKE_TEST_MYSQL_DSN"
			if driver == "postgres" {
				env = "DEVLAKE_TEST_POSTGRES_DSN"
			}
			dsn := os.Getenv(env)
			if dsn == "" {
				t.Skip("set " + env + " to a disposable database")
			}
			var dialect gorm.Dialector = mysql.Open(dsn)
			if driver == "postgres" {
				dialect = postgres.Open(dsn)
			}
			dalgorm.Init("01234567890123456789012345678901")
			database, err := gorm.Open(dialect, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := database.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			tables := []interface{}{&models.Blueprint{}, &models.BlueprintLabel{}, &models.BlueprintConnection{}, &models.BlueprintScope{}}
			require.NoError(t, database.AutoMigrate(tables...))
			for _, table := range tables {
				require.NoError(t, database.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(table).Error)
			}
			run(t, dalgorm.NewDalgorm(database))
		})
	}
}

func testBlueprint(name string, conns map[string][]string) *models.Blueprint {
	bp := &models.Blueprint{
		Name:       name,
		Mode:       models.BLUEPRINT_MODE_NORMAL,
		Enable:     true,
		CronConfig: "0 0 * * *",
		Labels:     []string{"a", "b"},
	}
	keys := make([]string, 0, len(conns))
	for k := range conns {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var plugin string
		var connectionId uint64
		_, err := fmt.Sscanf(strings.Replace(k, ":", " ", 1), "%s %d", &plugin, &connectionId)
		if err != nil {
			panic(err)
		}
		conn := &models.BlueprintConnection{PluginName: plugin, ConnectionId: connectionId}
		for _, scopeId := range conns[k] {
			conn.Scopes = append(conn.Scopes, &models.BlueprintScope{ScopeId: scopeId})
		}
		bp.Connections = append(bp.Connections, conn)
	}
	return bp
}

func scopeIds(prefix string, n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	return ids
}

// storedBlueprintState returns "plugin:connection" -> sorted scope ids as stored.
func storedBlueprintState(t *testing.T, db dal.Dal, blueprintId uint64) map[string][]string {
	var conns []*models.BlueprintConnection
	require.NoError(t, db.All(&conns, dal.Where("blueprint_id = ?", blueprintId)))
	var scopes []*models.BlueprintScope
	require.NoError(t, db.All(&scopes, dal.Where("blueprint_id = ?", blueprintId)))
	state := make(map[string][]string, len(conns))
	for _, c := range conns {
		state[fmt.Sprintf("%s:%d", c.PluginName, c.ConnectionId)] = []string{}
	}
	for _, s := range scopes {
		key := fmt.Sprintf("%s:%d", s.PluginName, s.ConnectionId)
		_, ok := state[key]
		require.Truef(t, ok, "scope %s stored without its connection %s", s.ScopeId, key)
		state[key] = append(state[key], s.ScopeId)
	}
	for k := range state {
		sort.Strings(state[k])
	}
	return state
}

func sortedCopy(ids []string) []string {
	out := append([]string{}, ids...)
	sort.Strings(out)
	return out
}

func TestSaveDbBlueprintDatabase(t *testing.T) {
	forEachTestDatabase(t, func(t *testing.T, db dal.Dal) {
		manager := NewBlueprintManager(db)

		t.Run("creates and reconciles connections and scopes", func(t *testing.T) {
			// 2,500 scopes spans several insert batches
			gitlab := scopeIds("", 2500)
			bp := testBlueprint("reconcile", map[string][]string{
				"gitlab:1":  gitlab,
				"jira:2":    {"10", "11"},
				"webhook:3": {},
			})
			require.NoError(t, manager.SaveDbBlueprint(bp))
			require.NotZero(t, bp.ID)
			require.Equal(t, map[string][]string{
				"gitlab:1":  sortedCopy(gitlab),
				"jira:2":    {"10", "11"},
				"webhook:3": {},
			}, storedBlueprintState(t, db, bp.ID))

			// add one scope, remove 1,500 (several delete batches), drop a
			// connection, add a connection
			changed := append(append([]string{}, gitlab[1500:]...), "new")
			bp.Connections = testBlueprint("", map[string][]string{
				"gitlab:1": changed,
				"jira:2":   {"11"},
				"github:4": {"r1"},
			}).Connections
			require.NoError(t, manager.SaveDbBlueprint(bp))
			require.Equal(t, map[string][]string{
				"gitlab:1": sortedCopy(changed),
				"jira:2":   {"11"},
				"github:4": {"r1"},
			}, storedBlueprintState(t, db, bp.ID))

			var labels []*models.BlueprintLabel
			require.NoError(t, db.All(&labels, dal.Where("blueprint_id = ?", bp.ID)))
			require.Len(t, labels, 2)
		})

		t.Run("ignores duplicate scopes and labels in the input", func(t *testing.T) {
			bp := testBlueprint("duplicates", map[string][]string{"jira:2": {"10", "10", "11"}})
			bp.Connections = append(bp.Connections, &models.BlueprintConnection{
				PluginName: "jira", ConnectionId: 2, Scopes: []*models.BlueprintScope{{ScopeId: "11"}, {ScopeId: "12"}},
			})
			bp.Labels = []string{"x", "x"}
			require.NoError(t, manager.SaveDbBlueprint(bp))
			require.Equal(t, map[string][]string{"jira:2": {"10", "11", "12"}}, storedBlueprintState(t, db, bp.ID))
		})

		t.Run("leaves the stored blueprint untouched when a write fails", func(t *testing.T) {
			bp := testBlueprint("atomic", map[string][]string{"gitlab:1": {"1", "2"}})
			require.NoError(t, manager.SaveDbBlueprint(bp))
			before := storedBlueprintState(t, db, bp.ID)

			// scope_id is varchar(255): the insert of the new scope fails
			// after the removal of scope "1" was already executed
			bp.Name = "atomic-renamed"
			bp.Connections = testBlueprint("", map[string][]string{
				"gitlab:1": {"2", strings.Repeat("x", 300)},
			}).Connections
			require.Error(t, manager.SaveDbBlueprint(bp))

			require.Equal(t, before, storedBlueprintState(t, db, bp.ID))
			stored, err := manager.GetDbBlueprint(bp.ID)
			require.NoError(t, err)
			require.Equal(t, "atomic", stored.Name)
		})

		t.Run("concurrent saves of different blueprints do not interfere", func(t *testing.T) {
			var wg sync.WaitGroup
			bps := make([]*models.Blueprint, 8)
			errs := make([]error, len(bps))
			for i := range bps {
				bps[i] = testBlueprint(fmt.Sprintf("concurrent-%d", i), map[string][]string{
					"gitlab:1": scopeIds("", 300),
				})
			}
			for i := range bps {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					errs[i] = manager.SaveDbBlueprint(bps[i])
				}(i)
			}
			wg.Wait()
			for i, bp := range bps {
				require.NoError(t, errs[i])
				require.Len(t, storedBlueprintState(t, db, bp.ID)["gitlab:1"], 300)
			}
		})

		t.Run("concurrent saves of the same blueprint never store a mix", func(t *testing.T) {
			// Saves of one blueprint serialize on its row: the result is exactly
			// one writer's connections, not a union or a mix of both.
			bp := testBlueprint("same", map[string][]string{"gitlab:1": {"1", "2"}})
			require.NoError(t, manager.SaveDbBlueprint(bp))
			inputs := []map[string][]string{
				{"gitlab:1": {"1", "3"}},
				{"gitlab:1": {"2", "4"}},
				{"gitlab:1": scopeIds("a", 500)},
				{"jira:2": {"9"}},
			}
			for round := 0; round < 10; round++ {
				var wg sync.WaitGroup
				errs := make([]error, len(inputs))
				for i := range inputs {
					wg.Add(1)
					go func(i int) {
						defer wg.Done()
						copyBp := *bp
						copyBp.Connections = testBlueprint("", inputs[i]).Connections
						errs[i] = manager.SaveDbBlueprint(&copyBp)
					}(i)
				}
				wg.Wait()
				got := storedBlueprintState(t, db, bp.ID)
				matched := false
				for i, in := range inputs {
					want := map[string][]string{}
					for k, v := range in {
						want[k] = sortedCopy(v)
					}
					if errs[i] == nil && fmt.Sprint(want) == fmt.Sprint(got) {
						matched = true
					}
				}
				require.Truef(t, matched, "round %d: stored state %v matches no successful input (errors: %v)", round, got, errs)
			}
		})
	})
}
