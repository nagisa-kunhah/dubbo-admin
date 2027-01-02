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
export function parsePayload(text: string, jsonl: boolean, count: number) {
  const lines = jsonl ? text.split('\n') : [text]
  let first: unknown[] | undefined
  let rows = 0
  for (const [index, line] of lines.entries()) {
    if (!line.trim() && jsonl) continue
    try {
      let unsafe = false
      const value = JSON.parse(line, (_, item) => {
        if (typeof item === 'number' && Math.abs(item) > Number.MAX_SAFE_INTEGER) unsafe = true
        return item
      })
      if (unsafe) return { errorLine: index + 1, unsafe: true } as const
      if (!Array.isArray(value) || value.length !== count) throw Error()
      first ??= value
      rows++
    } catch {
      return { errorLine: index + 1 } as const
    }
  }
  return first ? { first, rows } : { errorLine: 1 }
}

export interface DebugDraft {
  scope: string
  method: string
  signature?: string
  instance: string
  args: string
  timeout: number
  attachments: { key: string; value: string }[]
}
let pending: DebugDraft | undefined
export function setDraft(draft?: DebugDraft) {
  pending = draft
}
export function takeDraft(scope: string) {
  const result = pending
  pending = undefined
  return result?.scope === scope ? result : undefined
}
