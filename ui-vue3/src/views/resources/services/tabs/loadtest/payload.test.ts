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
import { it, expect } from 'vitest'
import { parsePayload, setDraft, takeDraft } from './payload'
it('validates every physical line before calling the provider', () => {
  expect(parsePayload('[1]\n\n{}', true, 1)).toEqual({ errorLine: 3 })
  expect(parsePayload('[1]\n[2,3]', true, 1)).toEqual({ errorLine: 2 })
  expect(parsePayload('  ', true, 0)).toEqual({ errorLine: 1 })
  expect(parsePayload('[]\r\n[]', true, 0)).toEqual({ first: [], rows: 2 })
  expect(parsePayload('[\n1\n]', false, 1)).toEqual({ first: [1], rows: 1 })
})
it('consumes debug input once within its service scope', () => {
  const d = { scope: 'a', method: 'm', instance: 'i', args: '[]', timeout: 1000, attachments: [] }
  setDraft(d)
  expect(takeDraft('b')).toBeUndefined()
  expect(takeDraft('a')).toBeUndefined()
  setDraft(d)
  expect(takeDraft('a')).toEqual(d)
  expect(takeDraft('a')).toBeUndefined()
})

it('blocks unsafe numbers in fixed inputs and every JSONL row before submission', () => {
  for (const id of ['9007199254740993', '-9007199254740993', '9007199254740993.0', '9007199254740993e0']) {
    const row = `[{"items":[{"id":${id}}]}]`
    expect(parsePayload(row, false, 1)).toEqual({ errorLine: 1, unsafe: true })
    expect(parsePayload('[1]\n' + row, true, 1)).toEqual({ errorLine: 2, unsafe: true })
  }
  expect(parsePayload('[9007199254740991,"9007199254740993"]', false, 2)).toEqual({
    first: [Number.MAX_SAFE_INTEGER, '9007199254740993'],
    rows: 1
  })
})
