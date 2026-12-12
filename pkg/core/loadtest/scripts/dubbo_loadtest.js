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
 */

import dubbo from 'k6/x/dubbo';
import exec from 'k6/execution';
import { SharedArray } from 'k6/data';

const config = JSON.parse(open(__ENV.LOADTEST_CONFIG_FILE));
const dataset = new SharedArray('dubbo_dataset', function () {
  const raw = open(__ENV.LOADTEST_DATASET_FILE);
  return raw
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
});

const scenarios = {};
if (config.warmupSec > 0) {
  scenarios.warmup = {
    executor: 'constant-vus',
    vus: config.concurrency,
    duration: `${config.warmupSec}s`,
    startTime: '0s',
    gracefulStop: '2s',
    tags: { phase: 'warmup' },
  };
  scenarios.measurement = {
    executor: 'constant-vus',
    vus: config.concurrency,
    duration: `${config.durationSec}s`,
    startTime: `${config.warmupSec}s`,
    gracefulStop: '3s',
    tags: { phase: 'measurement' },
  };
} else {
  scenarios.measurement = {
    executor: 'constant-vus',
    vus: config.concurrency,
    duration: `${config.durationSec}s`,
    startTime: '0s',
    gracefulStop: '3s',
    tags: { phase: 'measurement' },
  };
}

export const options = {
  scenarios,
  noUsageReport: true,
};

let client = null;

function ensureClient() {
  if (client === null) {
    client = dubbo.newClient({
      url: config.url,
      protocol: config.protocol,
      serialization: config.serialization,
      serviceName: config.serviceName,
      group: config.group || '',
      version: config.version || '',
      parameterTypes: config.parameterTypes || [],
    });
  }
  return client;
}

export default function () {
  const c = ensureClient();
  const phase = exec.scenario.name === 'warmup' ? 'warmup' : 'measurement';
  const rowIndex = dataset.length > 0 ? exec.scenario.iterationInTest % dataset.length : 0;
  const argsJSON = dataset.length > 0 ? dataset[rowIndex] : '[]';

  c.invoke(config.methodName, argsJSON, {
    timeoutMs: config.timeoutMs,
    attachments: config.attachments || {},
    phase,
  });
}
