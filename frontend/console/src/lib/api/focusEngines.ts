import { requestJSON } from './client.ts'
import type { FocusEngineList, FocusPipeline } from '../types'
import { focusPipelinePath } from './focus.ts'

// The engines a focus task can run on by ref and the role defaults
// (focus v3): GET /v1/focus/engines.
export function listFocusEngines(): Promise<FocusEngineList> {
  return requestJSON<FocusEngineList>('/v1/focus/engines')
}

// reserveFocusEngine reserves the next engine of a task: the switch
// happens at its next stage boundary. A refusal throws APIRequestError;
// its payload's code says why (consent_required carries who gets what).
export function reserveFocusEngine(sessionId: string, body: { request_id: string; expect_gen: number; to: string; consent?: boolean }): Promise<FocusPipeline> {
  return requestJSON<FocusPipeline>(`${focusPipelinePath(sessionId)}/engine`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function cancelFocusEngine(sessionId: string, requestId: string): Promise<FocusPipeline> {
  return requestJSON<FocusPipeline>(`${focusPipelinePath(sessionId)}/engine/cancel`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ request_id: requestId }),
  })
}
