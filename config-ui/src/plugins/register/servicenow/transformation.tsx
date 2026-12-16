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

import { Input } from 'antd';

import { Block, ExternalLink } from '@/components';
import { DOC_URL } from '@/release';

interface Props {
  entities: string[];
  transformation: any;
  setTransformation: React.Dispatch<React.SetStateAction<any>>;
}

export const ServiceNowTransformation = ({ entities, transformation, setTransformation }: Props) => {
  if (!entities.includes('TICKET')) {
    return null;
  }

  return (
    <Block
      title="Extra incident filter (optional)"
      description={
        <>
          A ServiceNow encoded query that is combined with the business service filter, e.g. <code>state!=8</code> to
          skip canceled incidents or <code>priority&lt;=2</code> for P1 and P2 only. After changing it, collect the data
          in full refresh mode. <ExternalLink link={DOC_URL.PLUGIN.SERVICENOW.TRANSFORMATION}>Learn more</ExternalLink>
        </>
      }
    >
      <Input
        style={{ width: 600 }}
        placeholder="state!=8"
        value={transformation.extraQuery ?? ''}
        onChange={(e) => setTransformation({ ...transformation, extraQuery: e.target.value })}
      />
    </Block>
  );
};
