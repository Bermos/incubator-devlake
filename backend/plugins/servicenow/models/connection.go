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

package models

import (
	"net/http"
	"strings"

	"github.com/apache/devlake/core/errors"
	"github.com/apache/devlake/core/plugin"
	"github.com/apache/devlake/core/utils"
	helper "github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/go-playground/validator/v10"
)

const (
	// AuthMethodBasic sends the username and password with every request (HTTP Basic auth).
	AuthMethodBasic = "BasicAuth"
	// AuthMethodOAuth2Password exchanges the username and password, together with the
	// client id and secret of an OAuth application registered in ServiceNow, for a
	// short-lived Bearer token (OAuth 2.0 resource owner password credentials grant).
	AuthMethodOAuth2Password = "OAuth2Password"
)

// ServiceNowConn holds the essential information to connect to the ServiceNow REST API
type ServiceNowConn struct {
	helper.RestConnection `mapstructure:",squash"`
	helper.BasicAuth      `mapstructure:",squash"`
	// AuthMethod is BasicAuth (default) or OAuth2Password
	AuthMethod   string `mapstructure:"authMethod" json:"authMethod" gorm:"type:varchar(20)"`
	ClientId     string `mapstructure:"clientId" json:"clientId" gorm:"type:varchar(255)"`
	ClientSecret string `mapstructure:"clientSecret" json:"clientSecret" gorm:"type:text;serializer:encdec"`

	// tokenSource caches the OAuth access token between requests of one api client.
	tokenSource *oauthTokenSource
}

// IsOAuth2 tells whether the connection uses the OAuth 2.0 password grant
func (conn *ServiceNowConn) IsOAuth2() bool {
	return conn.AuthMethod == AuthMethodOAuth2Password
}

// SetupAuthentication implements plugin.ApiAuthenticator
func (conn *ServiceNowConn) SetupAuthentication(req *http.Request) errors.Error {
	if !conn.IsOAuth2() {
		return conn.BasicAuth.SetupAuthentication(req)
	}
	if conn.tokenSource == nil {
		conn.tokenSource = newOAuthTokenSource(conn)
	}
	token, err := conn.tokenSource.Token()
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return nil
}

// ValidateConnection checks the fields required by the selected auth method
func (conn *ServiceNowConn) ValidateConnection(v *validator.Validate) errors.Error {
	if err := v.Struct(conn.RestConnection); err != nil {
		return errors.BadInput.Wrap(err, "validation failed")
	}
	if strings.TrimSpace(conn.Username) == "" || conn.Password == "" {
		return errors.BadInput.New("username and password are required")
	}
	switch conn.AuthMethod {
	case "", AuthMethodBasic:
		return nil
	case AuthMethodOAuth2Password:
		if strings.TrimSpace(conn.ClientId) == "" || conn.ClientSecret == "" {
			return errors.BadInput.New("clientId and clientSecret are required for OAuth2Password")
		}
		return nil
	default:
		return errors.BadInput.New("authMethod must be BasicAuth or OAuth2Password")
	}
}

// Sanitize hides the secrets of the connection
func (conn ServiceNowConn) Sanitize() ServiceNowConn {
	conn.Password = utils.SanitizeString(conn.Password)
	conn.ClientSecret = utils.SanitizeString(conn.ClientSecret)
	conn.tokenSource = nil
	return conn
}

var _ plugin.ApiAuthenticator = (*ServiceNowConn)(nil)

// ServiceNowConnection holds ServiceNowConn plus ID/Name for database storage
type ServiceNowConnection struct {
	helper.BaseConnection `mapstructure:",squash"`
	ServiceNowConn        `mapstructure:",squash"`
}

func (ServiceNowConnection) TableName() string {
	return "_tool_servicenow_connections"
}

// CustomValidate is called by the connection api helper on create and update
func (connection *ServiceNowConnection) CustomValidate(_ interface{}, v *validator.Validate) errors.Error {
	if strings.TrimSpace(connection.Name) == "" {
		return errors.BadInput.New("name is required")
	}
	return connection.ServiceNowConn.ValidateConnection(v)
}

// MergeFromRequest keeps the stored secrets when the PATCH body omits them or
// echoes their sanitized form, which is what the config UI does.
func (connection *ServiceNowConnection) MergeFromRequest(target *ServiceNowConnection, body map[string]interface{}) error {
	password := target.Password
	clientSecret := target.ClientSecret
	if err := helper.DecodeMapStruct(body, target, true); err != nil {
		return err
	}
	if target.Password == "" || target.Password == utils.SanitizeString(password) {
		target.Password = password
	}
	if target.ClientSecret == "" || target.ClientSecret == utils.SanitizeString(clientSecret) {
		target.ClientSecret = clientSecret
	}
	return nil
}

func (connection ServiceNowConnection) Sanitize() ServiceNowConnection {
	connection.ServiceNowConn = connection.ServiceNowConn.Sanitize()
	return connection
}
