export type SparkState = 'idle' | 'thinking' | 'focus' | 'running' | 'waiting' | 'done' | 'curious' | 'confused' | 'surprise' | 'excited' | 'wink' | 'laugh' | 'love' | 'shy' | 'cool' | 'sleep' | 'sad' | 'error';
export type SparkShape = 'auto' | 'classic' | 'round' | 'tall' | 'low' | 'swift';
export type SparkEvent = 'ready' | 'request_started' | 'context_reading' | 'tool_running' | 'approval_required' | 'task_succeeded' | 'task_failed' | 'task_cancelled' | 'approval_denied' | 'inactive';
export interface SparkFlame extends HTMLElement {
  play(state: SparkState, shape?: SparkShape): this;
  event(key: SparkEvent): this;
  pause(): this;
  resume(): this;
  blink(): void;
}
declare global { interface HTMLElementTagNameMap { "efp-flame": SparkFlame } }
