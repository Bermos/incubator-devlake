/*
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 */

import { useEffect } from 'react';
import type { RadioChangeEvent } from 'antd';
import { Radio, Input } from 'antd';

import { Block } from '@/components';

type Method = 'BasicAuth' | 'OAuth2Password';

interface Props {
  type: 'create' | 'update';
  initialValues: any;
  values: any;
  errors: any;
  setValues: (value: any) => void;
  setErrors: (value: any) => void;
}

export const Auth = ({ type, initialValues, values, setValues, setErrors }: Props) => {
  useEffect(() => {
    setValues({
      endpoint: initialValues.endpoint,
      authMethod: initialValues.authMethod || 'BasicAuth',
      username: initialValues.username,
      password: initialValues.password,
      clientId: initialValues.clientId,
      clientSecret: initialValues.clientSecret,
    });
  }, [
    initialValues.endpoint,
    initialValues.authMethod,
    initialValues.username,
    initialValues.password,
    initialValues.clientId,
    initialValues.clientSecret,
  ]);

  useEffect(() => {
    const oauth = values.authMethod === 'OAuth2Password';
    const complete =
      type === 'update' || (values.username && values.password && (!oauth || (values.clientId && values.clientSecret)));
    setErrors({
      endpoint: !values.endpoint ? 'endpoint is required' : '',
      auth: complete ? '' : 'auth is required',
    });
  }, [values]);

  const set = (key: string) => (e: React.ChangeEvent<HTMLInputElement>) => setValues({ [key]: e.target.value });

  const handleChangeMethod = (e: RadioChangeEvent) => {
    setValues({
      authMethod: e.target.value as Method,
      clientId: undefined,
      clientSecret: undefined,
    });
  };

  return (
    <>
      <Block
        title="Endpoint URL"
        description="The URL of your ServiceNow instance, e.g. https://your-company.service-now.com/"
        required
      >
        <Input
          style={{ width: 386 }}
          placeholder="https://your-company.service-now.com/"
          value={values.endpoint}
          onChange={set('endpoint')}
        />
      </Block>
      <Block
        title="Authentication Method"
        description="Use a service user with read access to the incident and cmdb_ci_service tables."
        required
      >
        <Radio.Group value={values.authMethod} onChange={handleChangeMethod}>
          <Radio value="BasicAuth">Basic Authentication</Radio>
          <Radio value="OAuth2Password">OAuth 2.0 (password grant)</Radio>
        </Radio.Group>
      </Block>
      <Block title="Username" required>
        <Input style={{ width: 386 }} placeholder="Your Username" value={values.username} onChange={set('username')} />
      </Block>
      <Block title="Password" required>
        <Input.Password
          style={{ width: 386 }}
          placeholder={type === 'update' ? '********' : 'Your Password'}
          value={values.password}
          onChange={set('password')}
        />
      </Block>
      {values.authMethod === 'OAuth2Password' && (
        <>
          <Block
            title="Client ID"
            description="The client ID of an OAuth API endpoint registered in ServiceNow (System OAuth > Application Registry)."
            required
          >
            <Input
              style={{ width: 386 }}
              placeholder="Your Client ID"
              value={values.clientId}
              onChange={set('clientId')}
            />
          </Block>
          <Block title="Client Secret" required>
            <Input.Password
              style={{ width: 386 }}
              placeholder={type === 'update' ? '********' : 'Your Client Secret'}
              value={values.clientSecret}
              onChange={set('clientSecret')}
            />
          </Block>
        </>
      )}
    </>
  );
};
