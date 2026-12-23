export interface GpuSample {
  index: number;
  name: string;
  power_w: number | null;
  memory_used_mib: number | null;
  memory_total_mib: number | null;
  memory_util_percent: number | null;
  frequency_mhz: number | null;
  temperature_c: number | null;
  /** Limits the card reports for itself; null when the kernel exposes none. */
  power_cap_w: number | null;
  frequency_max_mhz: number | null;
  temperature_crit_c: number | null;
  /** Which telemetry provider produced this reading. Present on every sample so
   *  a mixed machine can label its cards without a second request. */
  vendor: string;
  busy: boolean;
}

/** One llama-server slot's live occupancy.
 *
 *  A slot that reaches n_ctx truncates the reply it is producing, and a reply
 *  truncated inside a tool call leaves the client holding malformed JSON it
 *  will replay on every turn afterwards -- which llama.cpp then rejects, so the
 *  session is dead until it is started over. There is no warning before that
 *  happens, which is what this is for.
 */
export interface SlotInfo {
  id: number;
  /** This slot's own ceiling: --ctx-size divided by --parallel. */
  n_ctx: number;
  used: number;
  busy: boolean;
}

export interface ModelInfo {
  id: string;
  /** The inference engine that starts it: llamacpp, vllm. */
  provider?: string;
  provider_name?: string;
  name?: string;
  description?: string;
  running: boolean;
  state: 'stopped' | 'starting' | 'ready' | 'stopping' | string;
  proxy?: string | null;
  ttl?: number | null;
  /** --ctx-size from the config; the real ceiling for context usage. */
  ctx_size?: number | null;
  capabilities?: ModelCapabilities;
  /** The sampling flags this model's llama-swap entry carries. Only defaults on
   *  the server -- a request with its own values overrides them, which is what
   *  this console does -- so the panel seeds itself from these instead, and the
   *  config and the interface cannot say different things. */
  sampling?: Partial<ChatParams> | null;
  /** Where `sampling` came from: 'generation_config' (the weights folder's
   *  generation_config.json) and/or 'config' (the llama-swap entry's flags,
   *  which win). */
  sampling_from?: string[];
  /** The files this entry is made of. Two entries differing only in
   *  quantisation carry the same name and the same everything else, so this is
   *  what tells them apart -- and what says how much of the card each wants. */
  weights?: ModelWeight[];
  /** Live slot occupancy. Undefined for a model that is not running, and null
   *  when its server was started with --no-slots; neither means "empty". */
  slots?: SlotInfo[] | null;
}

export interface ModelWeight {
  /** As the entry names it: `<owner>/<repo>/<name>` in the primary location,
   *  `${models-dir-N}/<owner>/<repo>/<name>` in another. */
  filename: string;
  basename: string;
  repo: string;
  /** From the flag it appears under, not from the name. `mmproj` in a filename
   *  is a convention that holds until somebody renames a file. */
  role: 'model' | 'mmproj';
  exists: boolean;
  size_bytes: number;
  /** Other entries pointing at this same file. Not a problem: one BF16
   *  projector serves every quantisation of its model, so two entries sharing
   *  one is the design rather than a collision. */
  shared_with: string[];
  /** A split GGUF: how many shards, named by the first, sized together. */
  parts?: number;
  /** The key of the model location it is in. */
  location: string;
}

export interface ModelCapabilities {
  vision: boolean;
  audio: boolean;
  tools: boolean;
  /** 'live' when read from llama-server's /props, 'config' when only declared
   *  in the command line because the model is not running. */
  source: 'live' | 'config';
  /** The panel's sampling controls this model's engine takes, each under the
   *  name the engine wants. A control that is absent does not exist there. */
  params?: Record<string, string> | null;
  /** The reasoning_effort the model's chat template takes, by the template's
   *  own level names; absent when it takes none. */
  reasoning_effort?: { levels: string[]; default: string } | null;
  /** No Jinja chat template (a Mistral tokenizer): chat_template_kwargs are
   *  refused, thinking cannot be switched off, and reasoning_effort is a
   *  request field. */
  no_chat_template?: boolean;
}

export interface ComfyDevice {
  name: string;
  type: string;
  index: number;
  /** The whole card, as ComfyUI sees it: free drops when llama-server is
   *  on the card too, whether or not ComfyUI holds anything. */
  vram_total: number;
  vram_free: number;
  /** What torch itself has reserved in this process. */
  torch_vram_total: number;
  torch_vram_free: number;
}

/**
 * One running ComfyUI.
 *
 * There is a list of these rather than a single status because the card an
 * instance uses is fixed at launch -- so more than one card means more than one
 * instance, and picking a card means picking which one to open.
 */
/** ComfyUI-Manager's task queue, or null when the node is not installed. */
export interface ComfyManagerState {
  processing: boolean;
  done: number;
  total: number;
}

export interface ComfyInstance {
  port: number;
  /** Where Caddy republishes it behind the console's login, or null when no
   *  site block has been written for it yet. */
  public_port: number | null;
  /** The docker container publishing this port, which the live CPU and
   *  memory samples are keyed by. Null when docker cannot say. */
  container: string | null;
  /** Host GPU indices the container was given, the one it draws on first.
   *  Its own `device` figures are the card as torch sees it from inside,
   *  which on XPU reports the whole card free whatever llama-server holds;
   *  the host's GPU samples are the truth. */
  cards: number[];
  version: string | null;
  python: string;
  torch: string | null;
  device: ComfyDevice | null;
  queue_running: number;
  queue_pending: number;
  manager: ComfyManagerState | null;
  /** The newest ComfyUI release Manager knows of, asked at most hourly.
   *  Null until the first answer, or when there is no Manager to ask. */
  latest: string | null;
  latest_checked_at: number | null;
  /** The instance stopped answering and these numbers are the last ones it
   *  gave. ComfyUI serves nothing while a sampling step runs, so this is the
   *  normal state during a generation rather than a fault. */
  stale: boolean;
  /** Where the automatic restart after a node update stands: updating,
   *  waiting (for a render to finish), restarting, failed. */
  after_update?: 'updating' | 'waiting' | 'restarting' | 'failed' | 'current' | 'failed-nodes';
  /** What the update did, by Manager's own report, while its phase shows. */
  update_result?: { checked: number; updated: string[]; failed: string[] };
}

export interface ComfyRelease {
  current: string | null;
  latest: string | null;
  available: boolean;
}

/** What one instance's directories weigh. Null until the first walk. */
export interface ComfyStorage {
  path: string;
  /** Shared by every instance on the machine. */
  models_bytes: number | null;
  input_bytes: number | null;
  output_bytes: number | null;
  /** ComfyUI itself, the custom nodes and their environment. */
  install_bytes: number | null;
  measured_at: number | null;
}

export interface Throughput {
  eval_ms: number;
  tokens: number;
  tokens_per_second: number;
}

export interface InflightRequest {
  id: string;
  timestamp: string;
  model: string;
  req_path: string;
  method: string;
  remote_ip: string;
  resp_bytes: number;
  elapsed_ms: number;
  /** Sent all along and only ever discarded by this interface. An address says
   *  which machine; only this says whether that machine is running opencode,
   *  Codex or a browser -- which is the difference between "someone is working"
   *  and "a tab is open". */
  req_headers?: Record<string, string>;
  /** Not sent. llama-swap's inflight events describe requests that are running
   *  and end them with a bare `remove` carrying no body, so the stream never
   *  says how one finished. Refusal counts have to come from the journal or
   *  from activity.sqlite instead. */
  /** When this entry last changed, in browser time. llama-swap never deletes a
   *  finished request, so staleness is the only signal that it ended. */
  updated_at: number;
}

/**
 * The dev server proxies /api to the backend (see vite.config.ts), and in
 * production the UI is served from the same origin, so a relative base works in
 * both without a build-time switch.
 */
const BASE = '/api';

/**
 * What went wrong, in words, for a response that failed.
 *
 * The backend's `detail` says what actually happened -- which directory is off
 * limits, which permission is missing -- and dropping it for the status code
 * alone turns every refusal into the same unhelpful sentence.
 *
 * But it is not always there. A 502 comes from Caddy, not from the backend, and
 * its body is HTML: the JSON parse fails and there is nothing to read. The old
 * fallback was `res.statusText`, which over HTTP/2 is always the empty string --
 * the protocol has no reason phrase -- and an empty string is falsy but not
 * nullish, so `??` kept it. Every failed request through the proxy threw
 * `Error` with no message, which is exactly what a person then sees in the
 * console and cannot act on.
 */
async function failure(res: Response, path: string): Promise<string> {
  const body = await res.json().catch(() => null);
  const detail = typeof body?.detail === 'string' ? body.detail.trim() : '';
  if (detail) return detail;
  // A gateway status means the console's own backend did not answer -- it is
  // restarting, or it is down. Saying that is more use than the number.
  if (res.status === 502 || res.status === 503 || res.status === 504) {
    return '主控台後端沒有回應，可能正在重啟，請稍候再試';
  }
  return `${path} 回應 ${res.status}`;
}

async function get<T>(path: string): Promise<T> {
  const res = await fetch(`${BASE}${path}`);
  if (!res.ok) {
    // The backend's `detail` says what actually went wrong -- which directory
    // is off limits, which permission is missing. Dropping it for the status
    // code alone turns every refusal into the same unhelpful sentence.
    throw new Error(await failure(res, path));
  }
  return res.json() as Promise<T>;
}


// ---------------------------------------------------------------------------
// Web search
//
// On the backend because the sandbox cannot: its frame has no origin, so every
// request it makes carries `Origin: null`, and search engines -- like almost
// everything -- do not allow that. These go out from the server, which is not
// a browser and not subject to CORS.
// ---------------------------------------------------------------------------

export interface SearchResult {
  title: string;
  url: string;
  snippet: string;
  /** Which engines found it. Two agreeing is a different fact from one. */
  engines: string[];
  published: string | null;
}

export const webSearch = (query: string, limit = 8) =>
  get<{ query: string; results: SearchResult[]; answers: string[] }>(
    `/search?q=${encodeURIComponent(query)}&limit=${limit}`);

export const webRead = (url: string, query = '') =>
  get<{
    url: string; title?: string; content_type: string;
    text: string; truncated?: boolean; note?: string;
    /** Present when a query was given: which passages came back, and whether
     *  any of them matched it at all. */
    query?: string; matched?: boolean;
    /** Why nothing was selected: 'absent' if the page never says it,
     *  'everywhere' if every passage does. */
    reason?: string;
    passages_used?: number; passages_total?: number; chars_total?: number;
  }>(`/search/read?url=${encodeURIComponent(url)}`
    + (query ? `&query=${encodeURIComponent(query)}` : ''));

export const searchAvailable = () =>
  get<{ available: boolean }>('/search/available');

/** How the agent's web search (SearXNG) runs here: a unit or a container. */
export interface SearchService {
  installed: boolean;
  /** It answered just now. */
  available: boolean;
  unit?: string;
  container?: string;
  state: string;
  since: string;
}
export const fetchSearchService = () => get<SearchService>('/search/service');
export const restartSearch = () => send<{ ok: boolean }>('/search/restart', 'POST', {});

// ---------------------------------------------------------------------------
// Python sandbox
//
// The agent's run_python, on the server: one container per conversation under
// gVisor, no network, a real CPython that keeps its variables between calls.
// When it is not ready -- no runsc, no image yet -- the chat falls back to the
// Pyodide frame in the browser, so nothing here is required for chat to work.
// ---------------------------------------------------------------------------

export interface SandboxStatus {
  /** gVisor (runsc) is registered with Docker. Without it there is no
   *  isolation worth the name, and the server refuses to run anything. */
  runtime: boolean;
  /** `outdated`: an older image exists and still serves runs; a build
   *  replaces it. */
  state: 'absent' | 'building' | 'ready' | 'outdated' | 'error';
  /** Runs go to the server: runtime present and an image usable. */
  ready: boolean;
  image?: string;
  /** The tail of the build log when state is 'error'. */
  message?: string;
  /** Sandbox containers alive now. */
  sessions: number;
  /** Per-call limit, from the setting sandbox_timeout_s. */
  timeout_s: number;
  memory_gib: number;
  /** A container idle this long is removed, and its state with it. */
  idle_min: number;
}

/** A file the call created or changed in the working directory, relative
 *  to it. */
export interface SandboxFile {
  path: string;
  size: number;
}

export interface SandboxRun {
  stdout: string;
  stderr: string;
  value: string | null;
  error: string | null;
  images: string[];
  elapsed_ms: number;
  timed_out: boolean;
  truncated: boolean;
  files: SandboxFile[];
  /** Hit the time limit and was interrupted; the kernel and its variables
   *  are still there. */
  interrupted: boolean;
  /** The environment had to be (re)started, so earlier variables are gone. */
  reset: boolean;
}

export const fetchSandbox = () => get<SandboxStatus>('/sandbox');
export const buildSandbox = () => send<SandboxStatus>('/sandbox/build', 'POST', {});
export const removeSandbox = () => send<SandboxStatus>('/sandbox', 'DELETE');

/**
 * One call into a conversation's sandbox.
 *
 * Its own fetch rather than `send`, for the signal: stopping the chat aborts
 * the request, and the backend takes a cancelled request as the order to
 * interrupt the code. Without that a stopped answer would leave a loop
 * spinning in the container until the time limit.
 */
export async function sandboxRun(
  session: string, code: string, signal?: AbortSignal,
): Promise<SandboxRun> {
  const path = '/sandbox/run';
  const res = await fetch(`${BASE}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session, code }),
    signal,
  });
  if (!res.ok) throw new Error(await failure(res, path));
  return res.json() as Promise<SandboxRun>;
}

export const sandboxReset = (session: string) =>
  send<{ ok: boolean }>('/sandbox/reset', 'POST', { session });

/** A link rather than a fetch: the server sends it as an attachment, and the
 *  browser's own download takes the name it gives. It can 404 once the
 *  container idled out -- the file lived only there. */
export const sandboxFileUrl = (session: string, path: string) =>
  `${BASE}/sandbox/file?session=${encodeURIComponent(session)}&path=${encodeURIComponent(path)}`;
export const fetchModels = () => get<ModelInfo[]>('/models');
/** The model id of the most recent request, or null on a box with no history.
 *  For naming a model in a config file when none is loaded. */
export const fetchLastUsedModel = () =>
  get<{ model: string | null }>('/models/last-used').then((r) => r.model);

export async function unloadAll(): Promise<boolean> {
  const res = await fetch(`${BASE}/models/unload`, { method: 'POST' });
  return res.ok;
}

/** One tick of a request's lifecycle, parsed from llama-server's own progress
 *  lines. Slot and task together identify the request; neither does alone. */
export interface ProgressTick {
  slot: number;
  task: number;
  phase: 'prefill' | 'decode' | 'done';
  tokens: number;
  /** tokens/sec: ingestion rate while prefilling, tg_3s while decoding. */
  rate?: number;
  /** decode only: the cumulative average, which the 3s window is read against. */
  average?: number;
  progress?: number;
  elapsed?: number;
  /** done only: the reply ran into the context ceiling and was cut short. */
  truncated?: boolean;
  /** Set when the console measured the reply in its proxy (vLLM and other
   *  engines that log nothing per request); slot and task are then its own. */
  engine?: string;
}

/** One completed request, out of llama-swap's own store. */
export interface ActivityRow {
  ts: number;
  model: string;
  input: number;
  output: number;
  /** Tokens already in the window when this request began -- the x axis of the
   *  depth chart, and the thing generation speed falls off against. */
  depth: number;
  prompt_per_second: number;
  tokens_per_second: number;
  duration_ms: number;
  status: number | null;
}

export function fetchActivity(limit = 400, model?: string): Promise<ActivityRow[]> {
  const query = new URLSearchParams({ limit: String(limit) });
  if (model) query.set('model', model);
  return get<ActivityRow[]>(`/activity?${query}`);
}

export type StreamEvent =
  | { type: 'gpu'; data: GpuSample[] }
  | { type: 'journal'; data: JournalLine }
  | { type: 'modelStatus'; data: ModelInfo[] }
  | { type: 'throughput'; data: Throughput }
  | { type: 'progress'; data: ProgressTick }
  | { type: 'inflight'; data: { operation: string; request?: InflightRequest } }
  | { type: 'logData'; data: { data: string; source: string } }
  | { type: string; data: unknown };

/**
 * Subscribe to the merged event stream.
 *
 * EventSource reconnects on its own, but only for transport-level drops; the
 * backend restarting mid-stream surfaces as an error event, so `onError` exists
 * to let the UI show a disconnected state rather than silently going stale --
 * a dashboard that stops updating without saying so is worse than one that
 * admits it is offline.
 */
export function subscribe(
  onEvent: (event: StreamEvent) => void,
  onError?: (connected: boolean) => void,
): () => void {
  const source = new EventSource(`${BASE}/stream`);

  source.onopen = () => onError?.(true);
  source.onerror = () => onError?.(false);
  source.onmessage = (message) => {
    try {
      onEvent(JSON.parse(message.data) as StreamEvent);
    } catch {
      // A malformed frame should not take the stream down.
    }
  };

  return () => source.close();
}

// ---------------------------------------------------------------------------
// Model configuration
// ---------------------------------------------------------------------------

export interface ModelFile {
  /** How a model entry names it. In the primary location that is the path
   *  relative to it -- downloads land under `<owner>/<repo>/`, files predating
   *  that layout are bare names -- and in another location it is
   *  `${models-dir-N}/…`, which is also what the entry's cmd says. A
   *  safetensors model is one entry naming its directory. */
  filename: string;
  /** The key of the model location it is in. */
  location: string;
  format: 'gguf' | 'safetensors';
  /** What a safetensors model is stored as, from its config.json: bf16, fp16,
   *  fp8, awq, gptq, int4, mxfp4. `quantized` means the publisher did it, and
   *  the runtime must not be asked to do it again. */
  precision?: string;
  quantized?: boolean;
  /** The model class from config.json (Qwen3_5ForConditionalGeneration…). */
  architecture?: string;
  /** The repo it came from, empty for a file put there by hand or downloaded
   *  before the layout existed. Two repos ship the same quant under the same
   *  filename often enough that the name alone does not identify one. */
  repo: string;
  size_bytes: number;
  size_gib: number;
  modified: number;
  is_mmproj: boolean;
  /** What the file is to the models that name it, taken from the flag that
   *  names it: a projector is useless alone and a draft model is a second set
   *  of weights that exists only to be guessed with, so they are not the same
   *  kind of thing as the weights they sit beside. Inferred from the filename
   *  for a file nothing references, which is the only clue an orphan leaves. */
  role: 'weights' | 'projector' | 'draft' | 'lora' | 'control';
  /** Model IDs pointing at this file. Empty means it is an orphan. */
  used_by: string[];
}

export interface ModelFileRef {
  filename: string;
  exists: boolean;
  size_bytes: number;
  /** Other model IDs using the same file; deleting it would break them. */
  shared_with: string[];
}

export interface PartialFile {
  filename: string;
  location: string;
  size_bytes: number;
  size_gib: number;
}

export interface DeleteResult {
  ok: boolean;
  deleted: { filename: string; size_bytes: number }[];
  kept: { filename: string; reason: string }[];
}

export interface ModelSpec {
  id: string;
  name: string;
  description: string;
  model_file: string;
  ctx_size: number;
  n_gpu_layers: number;
  ttl: number;
  group: string | null;
  extra?: string;
  mmproj?: string | null;
  /** Sampling defaults written onto the server's command line. Only the fields
   *  that were set: absent means llama.cpp's own default, which is expressed by
   *  not naming the flag rather than by writing the default out -- the two
   *  differ the day llama.cpp changes one. */
  sampling?: Record<string, number | null> | null;
  /** `backend:index` -- `SYCL:0`, `CUDA:1`. Empty means unpinned, which is the
   *  only answer on a machine with one usable card. */
  /** One or more `backend:index` choices. A list is how a model is given both
   *  cards, which is what --split-mode needs to have any effect. */
  device?: string | string[];
  /** What is actually written in llama-swap's `env` for this model. Returned
   *  when reading a spec, so the form can tell which device it corresponds to;
   *  never sent back, because the device choice is what gets written. */
  env?: Record<string, string>;
  /** The launcher macro the entry starts through: llama-sycl, vllm-intel.
   *  Empty on save keeps the entry's launcher, or takes the default. */
  runtime?: string;
  /** Which software that launcher is, read back with a spec. */
  provider?: 'llamacpp' | 'vllm' | string;
  /** What the entry's weights are: a GGUF file or a safetensors directory. */
  format?: 'gguf' | 'safetensors';
  /** vLLM only. Empty quantisation serves the weights as published. */
  quantization?: string;
  gpu_memory_utilization?: number;
}

/** One provider on one vendor's cards, and what of it exists here. */
/** An engine build being pulled and written, in the background. */
export interface EngineInstall {
  provider: string;
  vendor: string;
  image: string;
  state: 'pulling' | 'writing' | 'done' | 'error';
  layers_done: number;
  layers_total: number;
  /** Bytes downloaded and to download, when the Engine API reports them. */
  bytes_done?: number;
  bytes_total?: number;
  message: string;
}

/** How far an image pull is, by bytes when they are known and by layers
 *  otherwise -- one layer can be most of an image, so layers alone stall. */
export function pullPercent(p: { layers_done: number; layers_total: number;
  bytes_done?: number; bytes_total?: number }): number {
  if (p.bytes_total) return Math.min(100, Math.round(((p.bytes_done ?? 0) / p.bytes_total) * 100));
  return p.layers_total ? Math.round((p.layers_done / p.layers_total) * 100) : 0;
}

/** The same, as words: "3.1 / 10.2 GB" when the bytes are known. */
export function pullText(p: { layers_done: number; layers_total: number;
  bytes_done?: number; bytes_total?: number }): string {
  if (p.bytes_total) {
    const gb = (n: number) => (n / 1e9).toFixed(1);
    return `${gb(p.bytes_done ?? 0)} / ${gb(p.bytes_total)} GB`;
  }
  return `${p.layers_done}/${p.layers_total} 層`;
}

/** One engine build on this machine: whether its launcher exists and is
 *  registered, its image, and who uses it. */
export interface EngineState {
  managed: boolean;
  enabled: boolean;
  image: string | null;
  /** How the launcher stands against the engine's record: `outdated` means
   *  the console wrote it from an older record and can rewrite it for
   *  `recommended`; `edited` means changed by hand, and left alone. */
  recipe?: 'current' | 'outdated' | 'edited';
  recommended?: string;
  image_size: string | null;
  install: EngineInstall | null;
  used_by: string[];
}

/** One image a build can run: the release, a nightly, another card family. */
export interface ImageChoice {
  image: string;
  label: string;
  note?: string;
}

export interface ProviderBuild {
  vendor: string;
  vendor_label: string;
  macro: string;
  image: string;
  /** The images to choose between, `image` first; one when there is no choice. */
  images: ImageChoice[];
  requires: string | null;
  /** False for a recipe written from documentation and not yet run on the
   *  vendor's hardware. */
  verified: boolean;
  state: EngineState;
}

/** Flags a model family needs on an engine; `match` is a regular expression
 *  against the architecture in config.json. */
export interface EngineRecommendation {
  match: string;
  flags: string[];
  note: string;
  /** The vendors' builds the rule is for; empty or absent is all. */
  vendors?: string[] | null;
}

/** One inference engine the store offers, from the registry under
 *  internal/providers/engines. Builds are listed only for the
 *  vendors with a card in this machine. */
export interface ProviderCard {
  key: string;
  name: string;
  summary: string;
  category: string;
  formats: string[];
  site: string;
  builds: ProviderBuild[];
  /** The engine a model uses unless it says otherwise; its last launcher
   *  cannot be removed. */
  default: boolean;
  /** How its entries are edited: llama.cpp's form or a server engine's. */
  form: 'llama' | 'server';
  icon: string;
  recommended: EngineRecommendation[];
  /** Builds of it registered by hand, such as a llama.cpp compiled here. */
  launchers: string[];
  /** Model entries that start through any of its launchers. */
  in_use: string[];
}

/** A launcher a model entry can be started through. */
export interface Runtime {
  macro: string;
  label: string;
  provider: string;
  vendor: string;
  formats: string[];
  form: 'llama' | 'server';
  /** False for a build somebody registered by hand, which the store leaves alone. */
  managed: boolean;
  /** Quantisations the runtime applies to bf16 weights as it loads them,
   *  from its own image. Empty for llama.cpp, whose quantisation is the file. */
  quantizations: { value: string; label: string; note: string; shrink: number }[];
  /** Stored precisions a model has been loaded in on this runtime (bf16, fp8,
   *  int4, …); any other is untested here rather than refused. */
  precisions?: string[];
}

export interface ProvidersPage {
  providers: ProviderCard[];
  runtimes: Runtime[];
}

export const fetchProviders = () => get<ProvidersPage>('/providers');

/** A card a configured llama-server can actually see -- which is not the same
 *  set as the cards in the machine. The NVIDIA card here is invisible to the
 *  SYCL build, so it cannot run a model no matter that it exists. */
export interface BackendDevice {
  backend: string;
  index: number;
  name: string;
  total_mib: number;
  launcher: string;
  env: Record<string, string>;
  pci_bdf_address: string | null;
}

export const fetchBackendDevices = () => get<BackendDevice[]>('/backends/devices');

/** One card in the machine, and whether anything here can run a model on it.
 *  A card with no runtime is not broken -- it may be doing images, or waiting
 *  for an image to be pulled -- so this reports rather than warns. */
export interface RuntimeCoverage {
  pci_bdf_address: string | null;
  name: string | null;
  vendor: string;
  /** Whether a configured llama-server enumerates this card. */
  llm: boolean;
  /** Whether a container bound to this card is running, and which they are. */
  images: boolean;
  containers: { name: string; state: string; image: string; ports: string }[];
  /** A launcher belongs to a backend, not a card: with two cards of one vendor
   *  the model switch moves both, and the row says so before it is touched. */
  shared_switch: boolean;
  /** The image side of the row. A card has two images behind it and they are
   *  nothing like the same size, so each names its own. */
  comfy: {
    template: { vendor: string; label: string; image: string; verified: boolean } | null;
    container: string | null;
    image: string | null;
    image_size: string | null;
    slot: string;
    /** A create or update running in the background. The images are 16-20 GB,
     *  so none of it happens inside the request that asked for it. */
    job: {
      card: string; action: 'create' | 'update';
      state: 'pulling' | 'starting' | 'done' | 'error';
      layers_done: number; layers_total: number;
      bytes_done?: number; bytes_total?: number; message: string;
    } | null;
  };
  runtime: {
    vendor: string; label: string; image: string;
    requires: string | null;
    /** False for a recipe written from documentation and never run here. */
    verified: boolean;
  } | null;
  /** What exists for this vendor. Null for a vendor with no template.
   *  `managed` is a launcher this console wrote -- a native build is covered
   *  but not managed, and is left alone. `enabled` is whether the config names
   *  it; the two come apart, which is the point of being able to switch one
   *  off without throwing away several gigabytes. */
  state: {
    managed: boolean;
    enabled: boolean;
    image: string | null;
    image_size: string | null;
    install: {
      vendor: string; image: string;
      state: 'pulling' | 'writing' | 'done' | 'error';
      layers_done: number; layers_total: number;
      bytes_done?: number; bytes_total?: number; message: string;
    } | null;
    /** Models started through this launcher. Non-empty means it cannot be
     *  switched off without breaking them. */
    used_by: string[];
  } | null;
}

export const fetchRuntimes = () => get<RuntimeCoverage[]>('/runtimes');
export const setCardRole = (
  pci_bdf_address: string, capability: 'images', on: boolean,
) => send<unknown>('/runtimes/card', 'POST', { pci_bdf_address, capability, on });

export const comfyAction = (
  name: string, action: 'update' | 'remove', delete_image = false,
) => send<{ ok: boolean }>('/runtimes/comfy', 'POST', { name, action, delete_image });

export type EngineAction = 'install' | 'update' | 'upgrade' | 'adopt' | 'enable' | 'disable' | 'remove';

/** Install, update, enable, disable or remove one engine's build for one
 *  vendor's cards; `upgrade` moves an outdated launcher to the recommended
 *  image. */
export const engineAction = (
  provider: string, vendor: string, action: EngineAction,
  options: { variant?: string; delete_image?: boolean; image?: string } = {},
) => send<unknown>('/runtimes/action', 'POST', { provider, vendor, action, ...options });

/** One image of an engine build's repository. */
export interface EngineTag {
  image: string;
  tag: string;
  /** release: a version, never moved; build: one numbered build; nightly:
   *  one day's, pinned by commit; rolling: moved to each new build. */
  kind: 'release' | 'build' | 'nightly' | 'rolling';
  /** When the registry last moved it. */
  updated?: string;
  /** The engine record's name and note, for the images it names. */
  label?: string;
  note?: string;
  recommended: boolean;
}

/** What is installed for a build, whether its tag has moved, and what else
 *  there is. */
export interface EngineVersions {
  image: string;
  /** What the image says it is (llama.cpp's build number), when it does. */
  version?: string;
  built?: string;
  kind: EngineTag['kind'];
  /** A rolling tag: the registry still points it at the build here. */
  up_to_date: boolean;
  /** A rolling tag that has moved: the build it points at now. */
  latest?: EngineTag;
  /** Releases after the installed one, newest first. */
  newer: EngineTag[];
  tags: EngineTag[];
  /** The registry could not be asked. */
  error?: string;
}

export const engineVersions = (provider: string, vendor: string) =>
  get<EngineVersions>(`/runtimes/versions?provider=${encodeURIComponent(provider)}&vendor=${encodeURIComponent(vendor)}`);

/** One container's CPU and memory at one moment, read from cgroup. */
export interface ContainerSample {
  name: string;
  t: number;
  memory: number;
  /** null when no limit is set, which is not the same as a limit of zero. */
  memory_limit: number | null;
  cpu_percent: number | null;
  /** Bytes per second in and out, over the container's own interfaces --
   *  loopback excluded, because a service talking to itself is not traffic. */
  net_rx: number | null;
  net_tx: number | null;
}

/** What each container's memory has been doing, for the window a page needs
 *  when it opens -- the live feed only carries what happens next, and the
 *  reason to look is usually something that already happened. */
export const fetchContainerHistory = (seconds = 900, points = 240) =>
  get<{
    interval: number;
    series: Record<string, {
      t: number; memory: number; cpu: number | null;
      rx: number | null; tx: number | null;
    }[]>;
  }>(
    `/containers/history?seconds=${seconds}&points=${points}`);

export const fetchModelFiles = () => get<ModelFile[]>('/models/files');
export const fetchConfig = () => get<{ raw: string; models: Record<string, unknown>; groups: Record<string, unknown> }>('/config');

async function send<T>(path: string, method: string, body?: unknown): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    throw new Error(await failure(res, path));
  }
  return res.json() as Promise<T>;
}

export const saveModel = (spec: ModelSpec) => send<{ ok: boolean }>('/models', 'POST', spec);
export const modelFileRefs = (id: string) =>
  get<ModelFileRef[]>(`/models/${encodeURIComponent(id)}/files`);
export const deleteModel = (id: string, deleteFiles = false) =>
  send<DeleteResult>(
    `/models/${encodeURIComponent(id)}?delete_files=${deleteFiles}`, 'DELETE',
  );
export const deleteFile = (filename: string) =>
  send<{ ok: boolean }>(`/files/${encodeURIComponent(filename)}`, 'DELETE');
export const fetchPartials = () => get<PartialFile[]>('/files/partials');
export const deletePartial = (filename: string) =>
  send<{ ok: boolean }>(`/files/partials/${encodeURIComponent(filename)}`, 'DELETE');
export const loadModel = (id: string) => send<{ ok: boolean }>(`/models/${encodeURIComponent(id)}/load`, 'POST');
export const saveConfigRaw = (raw: string) => send<{ ok: boolean }>('/config', 'PUT', { raw });

// ---------------------------------------------------------------------------
// Catalog
// ---------------------------------------------------------------------------

export interface CatalogRepo {
  repo_id: string;
  downloads: number;
  likes: number;
  last_modified: string;
  tags: string[];
  /** The Hub opens its files only to a signed-in user who accepted its terms. */
  gated?: boolean;
  /** How it is offered: a choice of GGUF files, or a folder of safetensors. */
  format?: CatalogFormat;
}

export interface CatalogFile {
  /** The first part. A model entry pointing at any other one fails to load. */
  filename: string;
  /** Every file this model is made of. One unless it was uploaded split. */
  parts: string[];
  part_count: number;
  /** Across all parts, which is what has to fit on disk and on the card. */
  size_bytes: number;
  size_gib: number;
  is_mmproj: boolean;
  /** True only when every part is present. Two of three is not a model.
   *  Checked under this repo's own directory, so another repo's file of the
   *  same name no longer reads as this one already being here. */
  on_disk: boolean;
  /** Where it is when on disk, else where it would land in the GGUF default
   *  location, named the way a model entry's --model points at it. */
  local_path: string;
  /** Copies of this filename already on disk from somewhere else. Not a
   *  refusal -- they cannot collide any more -- but downloading a second copy
   *  of something you have is usually a mistake and occasionally the point. */
  elsewhere: string[];
}

export interface DownloadStatus {
  repo_id: string;
  filename: string;
  /** The model location it is written to, and the result as a model entry
   *  names it. */
  location: string;
  local_path: string;
  total_bytes: number;
  downloaded_bytes: number;
  percent: number;
  state: string;
  error: string | null;
  mib_per_second: number;
  /** A GGUF file, or a repository downloaded whole; a folder has no filename. */
  kind?: 'file' | 'folder';
  files?: number;
  files_done?: number;
  /** The file a folder download is on. */
  current?: string;
}

/** What a GGUF would do on this machine, worked out from its header without
 *  downloading it. `confidence` says what the number rests on: `calibrated`
 *  reproduces a model measured here, `extrapolated` is the same physics applied
 *  to a shape nobody has measured (MoE), `rough` means something in the file is
 *  known to make the estimate optimistic. `notes` carries the reasons, and they
 *  matter more than the digits. */
export interface SpeedEstimate {
  tok_s: number;
  ms_per_token: number;
  read_gib_per_token: number;
  kv_kib_per_token: number;
  /** Cache depth the figure is quoted at -- generation slows as it fills. */
  depth: number;
  vram_gib: number;
  window: number;
  fits: boolean;
  confidence: 'calibrated' | 'extrapolated' | 'rough';
  notes: string[];
}

export interface FileEstimate {
  estimate: SpeedEstimate;
  architecture: string;
  layers: number | null;
  /** Blocks that actually hold a KV cache. A hybrid model caches on a minority
   *  of its layers, and using the block count instead overstates the cache
   *  several times over. */
  attention_layers: number;
  expert_count: number;
  expert_used_count: number;
  context_length: number | null;
  mtp: boolean;
  by_type: Record<string, number>;
}

export const estimateFile = (repo_id: string, parts: string[], size_bytes: number) =>
  send<FileEstimate>('/catalog/estimate', 'POST', { repo_id, parts, size_bytes });

// ---------------------------------------------------------------------------
// Runtime containers
// ---------------------------------------------------------------------------

export interface RuntimeCard {
  pci_bdf_address: string;
  name: string | null;
  vendor: string | null;
}

export interface RuntimeContainer {
  name: string;
  image: string;
  state: string;
  status: string;
  ports: string;
  created: string;
  restart_policy: string;
  /** Whether it asked for a card at all -- by a render node or a CUDA request. */
  wants_gpu: boolean;
  /** The cards it asked for that are actually in this machine. */
  cards: RuntimeCard[];
  /** It asked for a card and none of them are here. Docker keeps starting it
   *  anyway, so this is the only place the reason would appear. */
  orphaned: boolean;
}

/** Containers given a card this machine no longer has. */
export const fetchOrphanedContainers = () => get<RuntimeContainer[]>('/containers/orphaned');
export const controlContainer = (name: string, verb: 'restart' | 'start' | 'stop') =>
  send<{ ok: boolean }>('/runtime/container', 'POST', { name, verb });

/** What the catalog searches for: one GGUF file per model for llama.cpp, or a
 *  repository of safetensors a server engine loads as a folder. */
export type CatalogFormat = 'gguf' | 'safetensors';
/** What a search asks for: one format, or both at once. */
export type CatalogSearch = CatalogFormat | 'all';

export const searchCatalog = (q: string, format: CatalogSearch = 'gguf') =>
  get<CatalogRepo[]>(`/catalog/search?q=${encodeURIComponent(q)}&limit=20&format=${format}`);

/** A repository as a server engine loads it: what it needs of it, and what
 *  its config.json says the model is. */
export interface CatalogFolder {
  repo_id: string;
  files: { name: string; size_bytes: number }[];
  size_bytes: number;
  size_gib: number;
  /** It has safetensors weights and a config.json. */
  loadable: boolean;
  architecture: string;
  /** bf16, fp16, fp8, int4, awq, gptq, … as the model page names them. */
  precision: string;
  quantized: boolean;
  vision: boolean;
  mtp: boolean;
  context_length: number;
  /** One token of context in a 16-bit attention cache; 0 when unknown. `hybrid`:
   *  only some layers keep one, the rest are linear attention. */
  kv_bytes_per_token: number;
  hybrid: boolean;
  /** A mixture of experts' routed experts and how many a token uses; 0 dense. */
  experts: number;
  experts_active: number;
  /** Gated on the Hub; `needs_access` says what to do when it would not open. */
  gated: boolean;
  needs_access: string;
  /** All of it is in `location`; otherwise `location` is where a download
   *  would put it and `present_bytes` how much is already there. */
  on_disk: boolean;
  present_bytes: number;
  location: string;
  local_path: string;
}

/** The same model in another precision, read from the Hub before any
 *  config: its tags and its count of parameters by dtype. */
export interface CatalogVariant {
  repo_id: string;
  precision: string;
  size_gib: number;
  downloads: number;
  gated: boolean;
  /** The repository the others were quantised from. */
  base: boolean;
}

export const catalogVariants = (repoId: string) =>
  get<CatalogVariant[]>(`/catalog/variants?repo_id=${encodeURIComponent(repoId)}`);

/** The owner's Hugging Face token as the settings page shows it; the token
 *  itself never comes back. */
export interface HuggingFaceToken {
  set: boolean;
  hint: string;
  user: string;
}

export const fetchHuggingFace = () => get<HuggingFaceToken>('/settings/huggingface');
export const saveHuggingFace = (token: string) =>
  send<HuggingFaceToken>('/settings/huggingface', 'PUT', { token });
export const clearHuggingFace = () => send<HuggingFaceToken>('/settings/huggingface', 'DELETE');

export const catalogFolder = (repoId: string) =>
  get<CatalogFolder>(`/catalog/folder?repo_id=${encodeURIComponent(repoId)}`);

/** The whole repository; `location` left out is the safetensors default. */
export const startFolderDownload = (repo_id: string, location?: string) =>
  send<DownloadStatus>('/catalog/download', 'POST', { repo_id, folder: true, location });
export const catalogFiles = (repoId: string) =>
  get<CatalogFile[]>(`/catalog/files?repo_id=${encodeURIComponent(repoId)}`);
/** `location` is a model location's key; left out, the GGUF default. */
export const startDownload = (repo_id: string, filename: string, location?: string) =>
  send<DownloadStatus>('/catalog/download', 'POST', { repo_id, filename, location });
export const cancelDownload = (repo_id: string, filename: string) =>
  send<{ ok: boolean }>('/catalog/cancel', 'POST', { repo_id, filename });
export const fetchDownloads = () => get<DownloadStatus[]>('/catalog/downloads');

// ---------------------------------------------------------------------------
// ComfyUI
// ---------------------------------------------------------------------------

/** One instance's container, as something editable. The cards it holds are a
 *  `docker run` argument and nothing reads them back out of ComfyUI, so this is
 *  the only place the current answer exists. */
export interface ComfyConfig {
  name: string;
  /** What the container runs, with its size on this disk when docker can
   *  say -- the thing 更新映像 replaces. */
  image: string;
  image_size: string | null;
  cli_args: string;
  /** Where the container publishes on loopback. The outward port is derived
   *  from it, so this is the one that can be chosen. */
  port: number | null;
  public_port: number | null;
  /** The ports the console probes. Outside this range an instance exists and
   *  nothing here would ever find it again. */
  ports: number[];
  devices: string[];
  cards: {
    pci_bdf_address: string | null;
    name: string | null;
    vendor: string;
    held: boolean;
  }[];
}

export const fetchComfyConfig = (port: number) =>
  get<ComfyConfig>(`/comfyui/config?port=${port}`);

export const saveComfyConfig = (
  name: string, addresses: string[], cli_args: string, port?: number,
) => send<{ ok: boolean }>('/comfyui/config', 'POST',
  { name, addresses, cli_args, port });

export const fetchComfyInstances = () => get<ComfyInstance[]>('/comfyui/instances');
export const interruptComfy = (port: number) =>
  send<{ ok: boolean }>(`/comfyui/interrupt?port=${port}`, 'POST');

// The image track (PyTorch, oneAPI, Python) is not here: replacing it means
// replacing the container this would be running inside, so it stays a shell
// operation. These drive the other track -- ComfyUI and its custom nodes, which
// are git checkouts in the instance's own storage and are untouched by an image
// change.
export const checkComfyVersion = (port: number) =>
  send<ComfyRelease>(`/comfyui/version/check?port=${port}`, 'POST');
export const fetchComfyStorage = (port: number) =>
  get<ComfyStorage>(`/comfyui/storage?port=${port}`);
export const updateComfy = (port: number) =>
  send<{ ok: boolean }>(`/comfyui/update?port=${port}`, 'POST');
/** Empties the queue, interrupts the current generation, then stops the
 *  container -- so a picture in progress is cancelled, not killed. */
export const stopComfy = (port: number) =>
  send<{ ok: boolean }>(`/comfyui/stop?port=${port}`, 'POST');
export const restartComfy = (port: number) =>
  send<{ ok: boolean }>(`/comfyui/restart?port=${port}`, 'POST');

// ---------------------------------------------------------------------------
// Users and API keys
// ---------------------------------------------------------------------------

export interface User {
  id: number;
  username: string;
  display_name: string;
  role: string;
  created_at: number;
  key_count: number;
}

export interface ApiKey {
  id: number;
  user_id: number;
  username: string;
  name: string;
  prefix: string;
  created_at: number;
  last_used_at: number | null;
}

export const fetchUsers = () => get<User[]>('/users');
export const createUser = (payload: { username: string; password: string; display_name: string; role: string }) =>
  send<User>('/users', 'POST', payload);
export const deleteUser = (id: number) => send<{ ok: boolean }>(`/users/${id}`, 'DELETE');
export const setPassword = (id: number, password: string) =>
  send<{ ok: boolean }>(`/users/${id}/password`, 'POST', { password });
export const fetchApiKeys = () => get<ApiKey[]>('/api-keys');
export const createApiKey = (user_id: number, name: string) =>
  send<ApiKey & { secret: string }>('/api-keys', 'POST', { user_id, name });
export const deleteApiKey = (id: number) => send<{ ok: boolean }>(`/api-keys/${id}`, 'DELETE');

// ---------------------------------------------------------------------------
// Authentication
// ---------------------------------------------------------------------------

export interface Identity {
  user_id: number;
  username: string;
  role: string;
  via: 'session' | 'api-key';
}

export interface AuthState {
  identity: Identity | null;
  /** False only before the first account exists; it flips on by itself then. */
  enforcement: boolean;
  /** No account exists yet, and this browser has not opened the setup link. */
  setup?: boolean;
}

export const fetchAuth = async (): Promise<AuthState> => {
  const res = await fetch(`${BASE}/auth/me`);
  if (res.status === 401) {
    // Before the first account only the installer's setup link gets in; the
    // backend says so rather than leave a sign-in nobody can pass.
    const body = await res.clone().json().catch(() => null);
    if (body?.setup === true) return { identity: null, enforcement: false, setup: true };
  }
  if (!res.ok) throw new Error(await failure(res, '/auth/me'));
  return res.json() as Promise<AuthState>;
};
export const login = (username: string, password: string) =>
  send<{ id: number; username: string; role: string }>('/auth/login', 'POST', { username, password });
export const logout = () => send<{ ok: boolean }>('/auth/logout', 'POST');

// ---------------------------------------------------------------------------
// Chat
// ---------------------------------------------------------------------------

export interface ChatMessage {
  role: 'system' | 'user' | 'assistant' | 'tool';
  content: string;
  /** Qwen-style thinking, streamed separately from the answer. */
  reasoning?: string;
  /** Data URIs. Only sent to models whose /props reports vision support. */
  images?: string[];
  /** What the model asked to run. Present on an assistant turn that ended in
   *  `finish_reason: 'tool_calls'` rather than in an answer. */
  tool_calls?: ToolCall[];
  /** Which call this result answers. Required on a `tool` message; the server
   *  matches it back to the request that asked for it. */
  tool_call_id?: string;
}

export interface ToolCall {
  id: string;
  type: 'function';
  function: { name: string; arguments: string };
}

/** A tool the model may call, in the OpenAI schema llama-server accepts. */
export interface ToolSpec {
  type: 'function';
  function: {
    name: string;
    description: string;
    parameters: Record<string, unknown>;
  };
}

/** Sampling controls, named as llama.cpp's server accepts them. */
export interface ChatParams {
  temperature: number;
  max_tokens: number;
  top_p: number;
  top_k: number;
  min_p: number;
  repeat_penalty: number;
  presence_penalty: number;
  frequency_penalty: number;
  /** -1 lets the server's own seed apply; anything else is reproducible. */
  seed: number;
  /** Template-level: whether a <think> block is opened at all. */
  thinking: boolean;
  /** Sampling-level cap on thinking tokens. -1 defers to the server default,
   *  0 ends thinking immediately, N>0 allows that many. */
  reasoning_budget_tokens: number;
  /** Template-level: how hard the model is asked to think, for a model whose
   *  chat template takes reasoning_effort. Sent only when the model offers
   *  this level; otherwise the template's own default applies. */
  reasoning_effort: string;
  system: string;
}

export const DEFAULT_PARAMS: ChatParams = {
  temperature: 0.6,
  // Higher than any single reply needs, on purpose: this is a ceiling, not a
  // target. llama.cpp clamps n_predict to whatever context is left after the
  // prompt, so a model with a smaller window stops at its own limit rather
  // than erroring -- which is what makes one default safe across models.
  //
  // Matched to the 131072 the served models are configured with, so the
  // ceiling never lands below the window a model actually has.
  max_tokens: 131072,
  // Qwen's own generation_config; llama.cpp picks these up from the GGUF, and
  // repeating them here keeps the panel honest about what is in effect.
  top_p: 0.95,
  top_k: 20,
  min_p: 0.05,
  repeat_penalty: 1.0,
  presence_penalty: 0,
  frequency_penalty: 0,
  seed: -1,
  thinking: true,
  reasoning_budget_tokens: -1,
  // Qwen3.8's template defaults to xhigh, which adds "validate key
  // assumptions, consider plausible alternatives" to the system prompt. For
  // a chat that is more deliberation than most questions want, and the long
  // tail is where the model starts going round in circles.
  reasoning_effort: 'medium',
  system: '',
};

export interface ChatOptions {
  model: string;
  messages: ChatMessage[];
  params: ChatParams;
  signal?: AbortSignal;
  /** Offered to the model, or omitted entirely. An empty array is not the same
   *  as absent: some templates render a "you have no tools" preamble for it. */
  tools?: ToolSpec[];
  /** The model's `capabilities.params`: which sampling controls to send and
   *  under what names. Unknown means every control by llama-server's name. */
  paramNames?: Record<string, string> | null;
  /** The reasoning_effort levels the model's template takes; none means the
   *  field is not sent at all. */
  effortLevels?: string[] | null;
  /** The model's `capabilities.no_chat_template`. */
  noChatTemplate?: boolean;
}

/** The panel's sampling controls, by llama-server's names. */
export const SAMPLING_CONTROLS = [
  'temperature', 'top_p', 'top_k', 'min_p', 'repeat_penalty',
  'presence_penalty', 'frequency_penalty', 'seed', 'reasoning_budget_tokens',
] as const;

/**
 * The panel's values under the names the model's engine takes. A control the
 * engine lacks is left out rather than sent under a name it ignores or, as
 * vLLM does with min_p while it speculates, refuses outright. -1 on the seed
 * and the reasoning budget means "the server's own", which is saying nothing.
 */
function samplingFor(params: ChatParams, names?: Record<string, string> | null): Record<string, number> {
  const out: Record<string, number> = {};
  for (const control of SAMPLING_CONTROLS) {
    const name = names ? names[control] : control;
    if (!name) continue;
    const value = params[control];
    if ((control === 'seed' || control === 'reasoning_budget_tokens') && value < 0) continue;
    out[name] = value;
  }
  return out;
}

/**
 * llama-server's own measurements. These are the authoritative numbers: they
 * are taken inside the inference loop, so unlike anything timed in the browser
 * they exclude network transit, proxy hops and queue time.
 */
export interface Timings {
  /** Prompt tokens served from cache rather than recomputed. */
  cache_n: number;
  prompt_n: number;
  prompt_ms: number;
  prompt_per_second: number;
  predicted_n: number;
  predicted_ms: number;
  predicted_per_second: number;
}

export interface Usage {
  completion_tokens: number;
  prompt_tokens: number;
  total_tokens?: number;
  prompt_tokens_details?: { cached_tokens?: number };
}

export interface ChatDelta {
  content?: string;
  reasoning?: string;
  done?: boolean;
  usage?: Usage;
  timings?: Timings;
  /** 'stop' when the model finished, 'length' when it hit max tokens mid-answer,
   *  'tool_calls' when it stopped to ask for something to be run. */
  finish_reason?: string;
  /** Assembled so far. Rebuilt on every frame rather than sent as fragments,
   *  because the arguments arrive a few characters at a time and half a JSON
   *  object is not something a caller can do anything with. */
  tool_calls?: ToolCall[];
  /** llama-swap is loading the model: its latest status line. */
  loading?: string;
  /** The load finished; what comes after is the model's own. */
  loaded?: boolean;
}

/**
 * Stream a chat completion.
 *
 * Uses fetch rather than EventSource because EventSource cannot issue a POST,
 * and the request body is the whole conversation. The SSE framing is therefore
 * parsed here by hand.
 */
/**
 * A stored image, as the bytes the model needs.
 *
 * Images live on disk now and reach the browser as `/api/blobs/…`, which is
 * what an `<img src>` wants and not what llama-server does -- it is handed a
 * conversation, not a page, and cannot fetch a relative URL from a host it
 * knows nothing about. So a reference is read back and inlined here, in the
 * one place a request is built.
 *
 * Cached because a long thread re-sends the same picture on every turn. The
 * blob URL is content-addressed and immutable, so the cache can never be
 * stale.
 */
const inlined = new Map<string, string>();

async function inline(source: string): Promise<string> {
  if (source.startsWith('data:')) return source;
  const already = inlined.get(source);
  if (already) return already;
  const response = await fetch(source, { credentials: 'same-origin' });
  if (!response.ok) return source;
  const blob = await response.blob();
  const encoded = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
  inlined.set(source, encoded);
  return encoded;
}

export async function* chatStream(options: ChatOptions): AsyncGenerator<ChatDelta> {
  const withImages = await Promise.all(([
    ...(options.params.system.trim()
      ? [{ role: 'system' as const, content: options.params.system.trim() }]
      : []),
    ...options.messages,
  ] as ChatMessage[]).map(async (message) => ({
    ...message,
    images: message.images?.length
      ? await Promise.all(message.images.map(inline))
      : undefined,
  })));

  const response = await fetch('/v1/chat/completions', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    signal: options.signal,
    body: JSON.stringify({
      model: options.model,
      ...samplingFor(options.params, options.paramNames),
      max_tokens: options.params.max_tokens,
      // An engine without a Jinja template refuses chat_template_kwargs
      // outright, and always thinks; only how hard is the caller's to say.
      ...(options.noChatTemplate
        ? (options.effortLevels?.includes(options.params.reasoning_effort)
          ? { reasoning_effort: options.params.reasoning_effort }
          : {})
        : {
          chat_template_kwargs: {
            enable_thinking: options.params.thinking,
            ...(options.params.thinking && options.effortLevels?.includes(options.params.reasoning_effort)
              ? { reasoning_effort: options.params.reasoning_effort }
              : {}),
          },
        }),
      // A message with images has to use the content-parts form; plain text
      // stays a plain string, because some servers reject the array form when
      // no mmproj is loaded.
      messages: withImages.map(({ role, content, images }) =>
        images?.length
          ? {
              role,
              content: [
                ...images.map((url) => ({ type: 'image_url', image_url: { url } })),
                { type: 'text', text: content },
              ],
            }
          : { role, content },
      ),
      // Omitted rather than sent empty: some chat templates render a "you have
      // no tools" preamble for an empty array, which is worse than silence.
      ...(options.tools?.length ? { tools: options.tools } : {}),
      stream: true,
      stream_options: { include_usage: true },
      // Makes llama-server attach its own timings to the final chunk.
      timings_per_token: true,
    }),
  });

  if (!response.ok || !response.body) {
    const detail = await response.text().catch(() => response.statusText);
    // OpenAI-shaped refusals carry the sentence worth reading inside JSON.
    let said = detail;
    try {
      const parsed = JSON.parse(detail);
      said = parsed?.error?.message ?? parsed?.detail ?? detail;
    } catch { /* not JSON: shown as it came */ }
    throw new Error(String(said).slice(0, 300) || `HTTP ${response.status}`);
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';

  /**
   * Tool calls arrive in pieces and have to be sewn back together here.
   *
   * Measured against this llama-server: the name and id come whole in the first
   * frame, then the arguments follow a few characters at a time -- `{`,
   * `"index":`, `0`, `}` across four frames for one two-field object. Nothing
   * downstream can use half of a JSON literal, so the accumulator lives here
   * and every frame yields the whole of what is known so far.
   *
   * Keyed by the delta's own `index`, not by position: a model may open a
   * second call before finishing the first, and the fragments are labelled for
   * exactly that reason.
   */
  const building = new Map<number, ToolCall>();

  /*
   * llama-swap (sendLoadingState) streams a model's load as reasoning text
   * ahead of the reply: a rule of box-drawing characters, "llama-swap loading
   * model: <id>", a line per few seconds, "Done! (36.29s)", and a closing rule.
   * Taken for reasoning it was saved as the model's thoughts, counted in its
   * thinking time and speed, and when the engine then refused the request the
   * reply was that text alone. So it is split off here and reported as what it
   * is. Reasoning is held back only while it could still be that header.
   */
  const RULE = /^━+\s*$/m;
  let load = 'maybe' as 'maybe' | 'in' | 'out';
  let held = '';
  let loadedSeen = false;
  let sawReply = false;
  // The loader's block is followed by a blank line or two of its own.
  let trimLead = false;
  const fromLoader = (text: string): ChatDelta[] => {
    held += text;
    if (load === 'maybe') {
      const header = '━';
      const looksLike = held.trimStart().startsWith(header);
      if (!looksLike && held.trim().length > 0) {
        load = 'out';
        const all = held; held = '';
        return [{ reasoning: all }];
      }
      if (!held.includes('llama-swap loading model')) return [];
      load = 'in';
    }
    // Inside the block: everything up to the second rule is the loader's.
    const lines = held.split('\n');
    const rules = lines.reduce<number[]>((at, line, i) => (RULE.test(line) ? [...at, i] : at), []);
    if (rules.length < 2) {
      const status = lines.filter((l) => l.trim() && !RULE.test(l)).pop() ?? '';
      return [{ loading: status.replace(/\s*\.{3,}\s*$/, '…') }];
    }
    load = 'out';
    loadedSeen = true;
    const rest = lines.slice(rules[1] + 1).join('\n').replace(/^\s+/, '');
    held = '';
    if (rest) sawReply = true;
    trimLead = !rest;
    return rest ? [{ loaded: true }, { reasoning: rest }] : [{ loaded: true }];
  };

  const absorb = (fragments: unknown): ToolCall[] | undefined => {
    if (!Array.isArray(fragments)) return undefined;
    for (const piece of fragments) {
      const at = typeof piece?.index === 'number' ? piece.index : 0;
      const call = building.get(at) ?? {
        id: '', type: 'function' as const, function: { name: '', arguments: '' },
      };
      if (piece.id) call.id = piece.id;
      if (piece.function?.name) call.function.name = piece.function.name;
      if (piece.function?.arguments) call.function.arguments += piece.function.arguments;
      building.set(at, call);
    }
    return [...building.entries()]
      .sort(([a], [b]) => a - b)
      .map(([, call]) => call);
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    // Frames are separated by a blank line; a partial frame stays in the
    // buffer until its terminator arrives.
    const frames = buffer.split('\n\n');
    buffer = frames.pop() ?? '';

    for (const frame of frames) {
      const line = frame.split('\n').find((l) => l.startsWith('data:'));
      if (!line) continue;
      const payload = line.slice(5).trim();
      if (payload === '[DONE]') {
        yield { done: true };
        continue;
      }
      let parsed;
      try {
        parsed = JSON.parse(payload);
      } catch {
        // A malformed frame should not abort the stream.
        continue;
      }
      // A server that refuses the request after the stream has opened says so
      // in a frame of its own, under a 200: vLLM does this for a sampling
      // field it cannot honour. Shown, rather than ending in an empty reply.
      if (parsed?.error) {
        throw new Error(parsed.error.message ?? JSON.stringify(parsed.error));
      }
      {
        const delta = parsed.choices?.[0]?.delta ?? {};
        let reasoning: string | undefined = delta.reasoning_content ?? delta.reasoning ?? undefined;
        if (load !== 'out') {
          if (reasoning) {
            for (const d of fromLoader(reasoning)) yield d;
            reasoning = undefined;
          } else if (delta.content || delta.tool_calls) {
            // The reply began without a load in front of it.
            if (held) yield { reasoning: held };
            held = '';
            load = 'out';
          }
        }
        if (trimLead && reasoning) {
          reasoning = reasoning.replace(/^\s+/, '') || undefined;
          if (reasoning) trimLead = false;
        }
        if (delta.content) trimLead = false;
        if (delta.content || reasoning || delta.tool_calls || parsed.choices?.[0]?.finish_reason) {
          sawReply = true;
        }
        yield {
          content: delta.content ?? undefined,
          reasoning,
          usage: parsed.usage ?? undefined,
          timings: parsed.timings ?? undefined,
          finish_reason: parsed.choices?.[0]?.finish_reason ?? undefined,
          tool_calls: absorb(delta.tool_calls),
        };
      }
    }
  }
  // A load that ended the stream: llama-swap had already answered 200 when the
  // engine refused the request, and nothing of the refusal reached here.
  if (load === 'in' || (loadedSeen && !sawReply)) {
    throw new Error('模型載入完成，但沒有回覆。可能是請求被引擎拒絕，請查看「日誌」頁。');
  }
  if (load === 'maybe' && held) yield { reasoning: held };
}

// ---------------------------------------------------------------------------
// Endpoints
// ---------------------------------------------------------------------------

export interface Endpoint {
  key: string;
  label: string;
  scheme: 'http' | 'https';
  port: number;
  path: string;
  note: string;
  encrypted: boolean;
  /** Probed server-side, so a listed endpoint is one that answers. */
  listening: boolean;
}

export const fetchEndpoints = () => get<Endpoint[]>('/endpoints');

export interface NetworkHost {
  key: string;
  label: string;
  host: string;
  note: string;
  tailscale?: boolean;
  /** True when a publicly trusted certificate is obtainable for this name. */
  cert_available?: boolean;
}

export interface NetworkInfo {
  hosts: NetworkHost[];
  tailscale: {
    running: boolean;
    ip: string | null;
    dns_name: string | null;
    cert_domains: string[];
  } | null;
}

export const fetchNetwork = () => get<NetworkInfo>('/network');

export interface SystemSample {
  cpu: {
    /** null until two /proc/stat readings exist -- utilisation is a rate. */
    percent: number | null;
    cores: number | null;
    model: string | null;
    load: number[];
  };
  memory: { total_bytes: number; available_bytes: number; used_bytes: number; percent: number };
  swap: { total_bytes: number; used_bytes: number; percent: number };
  disks: {
    path: string;
    total_bytes: number;
    used_bytes: number;
    /** What an ordinary process may write. */
    free_bytes: number;
    /** Root-reserved blocks. used + free + reserved === total. */
    reserved_bytes: number;
    percent: number;
  }[];
  uptime_seconds: number | null;
}


// ---------------------------------------------------------------------------
// GPU history and devices
// ---------------------------------------------------------------------------

export interface GpuPoint {
  /** Unix seconds. Absolute, not "seconds since page load", so the chart can
   *  show history collected before this browser connected. */
  t: number;
  power: number | null;
  vram: number | null;
  freq: number | null;
  temp: number | null;
  util: number | null;
}

export interface GpuDeviceGroup {
  title: string;
  rows: { key: string; label: string; value: string }[];
}

export interface GpuDevice {
  index: number;
  name: string;
  drm_device: string;
  pci_bdf_address: string;
  state: string;
  /** Which telemetry provider produced this card. Every vendor that finds
   *  hardware contributes now, so on a mixed machine "device 1" says nothing
   *  useful without it. */
  vendor: 'intel' | 'nvidia' | 'amd' | string;
  groups: GpuDeviceGroup[];
  live: GpuSample | null;
  /** The link into the board, null where sysfs does not say. */
  pcie: PCIeLink | null;
}

/** How a card is connected to the board. */
export interface PCIeLink {
  /** What the card and its slot agree on: "PCIe 4.0 x8". */
  link: string;
  /** What the card itself can do: "PCIe 5.0 x16". */
  card: string;
  /** The slot is slower or narrower than the card. */
  slot_limited: boolean;
  /** Fewer lanes connected than agreed: a card not fully seated, or a slot
   *  sharing its lanes. */
  narrower_now?: number;
}

/** One thing holding a card: a loaded model or a container. */
export interface GpuOccupant {
  kind: 'model' | 'container';
  name: string;
  /** The model's inference engine: llama.cpp, vLLM. */
  engine?: string;
  state: string;
  /** How many cards it spans. */
  cards: number;
}

/** Series keyed by device index. JSON object keys arrive as strings. */
export const fetchGpuHistory = (seconds = 900, points = 600) =>
  get<{ interval: number; devices: Record<string, GpuPoint[]> }>(
    `/gpu/history?seconds=${seconds}&points=${points}`);
export const fetchGpuDevices = () => get<GpuDevice[]>('/gpu/devices');
/** What holds each card now, keyed by PCI address. */
export const fetchGpuOccupants = () => get<Record<string, GpuOccupant[]>>('/gpu/occupants');

export interface Channel {
  key: string;
  label: string;
  port: number;
  encrypted: boolean;
  note: string;
  enabled: boolean;
  /** False when the .caddy file is missing altogether. */
  present: boolean;
  /** Networks allowed to reach it. 'wan' means every interface. */
  scopes: string[];
  /** Every port the channel's Caddy file actually opens. One channel stopped
   *  being one port when ComfyUI grew a site block per instance. */
  ports: number[];
}

export interface ChannelState {
  channels: Channel[];
  addresses: { lan: string | null; tailscale: string | null; wan: string };
}

export const fetchChannels = () => get<ChannelState>('/channels');

export interface JournalLine {
  /** Unix seconds, from the journal's own clock. */
  t: number;
  unit: string;
  /** Human name for the unit, resolved by the backend. */
  label: string;
  level: 'info' | 'warn' | 'error';
  /** The readable part: a structured line's message, or the whole line. */
  text: string;
  /** The console's own polling of llama-swap and Caddy, hidden by default. */
  noise?: boolean;
  /** The line as the program wrote it, when that was a JSON object. */
  raw?: string;
  /** Key/value pairs behind an expander, for lines that carried structure.
   *  Null when there is nothing more than the text itself. */
  fields: [string, string][] | null;
}

export const fetchLogs = (limit = 400) =>
  get<{ lines: JournalLine[]; units: Record<string, string> }>(`/logs?limit=${limit}`);

/** A window of history from the journal and docker's own files, not from the
 *  buffer the followers fill. Counts cover everything that matched; `lines`
 *  is the newest `limit` of them. */
export interface LogsQuery {
  lines: JournalLine[];
  total: number;
  truncated: boolean;
  scanned: number;
  /** The window was too big to read to the end; `reached` says how far
   *  back the read got before it stopped. */
  scan_cap: boolean;
  reached: number | null;
  by_level: Record<string, number>;
  by_unit: Record<string, number>;
  since: number;
  until: number;
}

export const queryLogs = (opts: {
  since: number; until: number; units?: string[]; levels?: string[]; q?: string;
  noise?: boolean; limit?: number;
}) => {
  const p = new URLSearchParams({
    since: String(Math.floor(opts.since)), until: String(Math.ceil(opts.until)),
    limit: String(opts.limit ?? 5000), noise: String(opts.noise ?? false),
  });
  if (opts.units?.length) p.set('units', opts.units.join(','));
  if (opts.levels?.length) p.set('levels', opts.levels.join(','));
  if (opts.q) p.set('q', opts.q);
  return get<LogsQuery>(`/logs/query?${p.toString()}`);
};

export interface LogSource {
  unit: string;
  label: string;
  kind: 'unit' | 'container';
  present: boolean;
  /** systemd's ActiveState or docker's State, as they say it. */
  state: string;
  following: boolean;
  buffered: number;
  last_t: number | null;
}

export interface LogSources {
  sources: LogSource[];
  journal: {
    available: boolean;
    persistent: boolean;
    disk_usage: string;
    oldest: number | null;
    newest: number | null;
  };
}

export const fetchLogSources = () => get<LogSources>('/logs/sources');

/**
 * Open or close one channel.
 *
 * The failure detail is unwrapped rather than swallowed: when the backend rolls
 * a change back it explains why in `detail`, and that sentence is the only
 * account the user gets of what happened to their proxy.
 */
export async function setChannel(key: string, enabled: boolean) {
  const res = await fetch(`${BASE}/channels/${key}`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ enabled }),
  });
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error(body?.detail ?? `切換失敗（${res.status}）`);
  return body as { changed: boolean } & ChannelState;
}

/** Which networks may reach a channel. Same rollback semantics as above. */
export async function setChannelScopes(key: string, scopes: string[]) {
  const res = await fetch(`${BASE}/channels/${key}/scopes`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ scopes }),
  });
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error(body?.detail ?? `套用失敗（${res.status}）`);
  return body as { changed: boolean } & ChannelState;
}

/** What is installed, shaped the way the machine is arranged rather than as a
 *  flat list: one launcher row per vendor, one ComfyUI row per instance. */
export interface VersionReport {
  /** This project's own version, which the report used to omit -- it named
   *  every moving part except itself. */
  console: string;
  inference: {
    launchers: { launcher: string; version: string; built: string }[];
    /** The build serving right now, when a model is loaded. It can differ from
     *  what the launcher reports if the binary was replaced underneath it. */
    running: string | null;
    source: string | null;
    swap: string | null;
  };
  comfyui: {
    port: number; device: string;
    comfyui: string | null; pytorch: string | null; python: string | null;
  }[];
  system: { label: string; value: string }[];
}

/** One launch flag, as the program that has it describes itself. Read from the
 *  binary rather than listed here: llama.cpp moves its flags between builds and
 *  a list in the source would offer somebody a switch their build refuses. */
export interface LaunchFlag {
  names: string[];
  group: string;
  help: string;
  takes_value: boolean;
}

export const fetchFlags = (
  source: { kind: 'llama-server' } | { kind: 'comfyui'; container: string },
) => get<{ flags: LaunchFlag[] }>(
  source.kind === 'comfyui'
    ? `/flags/comfyui?container=${encodeURIComponent(source.container)}`
    : '/flags/llama-server',
).then((d) => d.flags);

export const fetchVersions = () => get<VersionReport>('/versions');

/** Just this project's version. Separate from the report above, which probes
 *  llama-swap, Caddy, llama.cpp, every ComfyUI instance and the GPU -- two
 *  thirds of a second of subprocesses to answer a constant. */
export const fetchConsoleVersion = () =>
  get<{ version: string }>('/version').then((d) => d.version);

/** The newest TenkStack on GitHub against this installation. Every
 *  installation asks for itself; `error` is why it could not. */
export interface Release {
  current: string;
  repo: string;
  arch: string;
  latest: string | null;
  newer: boolean;
  name: string;
  body: string;
  url: string;
  published_at: number | null;
  assets: { name: string; url: string; size: number }[];
  checked_at: number | null;
  error?: string;
  can_apply: boolean;
  apply_note?: string;
}

export const fetchRelease = () => get<Release>('/release');
export const checkRelease = () => send<Release>('/release/check', 'POST');
export const applyRelease = () =>
  send<{ ok: boolean; version: string; path: string; restarting: boolean; unit?: string; detail?: string }>(
    '/release/apply', 'POST');

// ---------------------------------------------------------------------------
// The console's own settings, and the machine it is installed on
// ---------------------------------------------------------------------------

/** One knob: what it is, what it is now, and what it may be. The bounds are
 *  enforced by the server too — the API is reachable without this page. */
export interface Setting {
  name: string;
  label: string;
  /** One line under the label. */
  note: string;
  /** The longer explanation, behind an info mark; absent when there is none. */
  detail?: string;
  value: number;
  default: number;
  minimum: number;
  maximum: number;
  unit: string;
  group: string;
}

export interface MachinePath {
  variable: string;
  label: string;
  path: string;
  exists: boolean;
}

export interface MachineUnit {
  name: string;
  active: string;
  sub: string;
  since: string;
  note: string;
}

export const fetchSettings = () => get<Setting[]>('/settings');

// ---------------------------------------------------------------------------
// Model locations
// ---------------------------------------------------------------------------

/** A download format, and the runtime that loads it. */
export type ModelFormat = 'gguf' | 'safetensors';

/** One directory models are downloaded to and read from, at most `max`. The
 *  key is the llama-swap macro model entries name it by: models-dir for the
 *  primary, which cannot be removed, models-dir-2 to models-dir-5 for the
 *  rest. */
export interface ModelLocation {
  key: string;
  path: string;
  label: string;
  primary: boolean;
  /** The formats new downloads of which land here. Each format has one. */
  default_for: ModelFormat[];
  exists: boolean;
  writable: boolean;
  free_bytes: number;
  total_bytes: number;
  models: number;
  used_bytes: number;
  /** Model entries loading from here, which stops it being removed. */
  in_use: string[];
}

export interface ModelLocations {
  locations: ModelLocation[];
  max: number;
}

export const fetchModelLocations = () => get<ModelLocations>('/model-locations');
export const addModelLocation = (path: string, label: string) =>
  send<ModelLocation>('/model-locations', 'POST', { path, label });
/** Renames a location and, with `path`, points it at another directory --
 *  refused unless every file a model loads from it is already there. */
export const updateModelLocation = (key: string, label: string, path?: string) =>
  send<ModelLocations>(`/model-locations/${encodeURIComponent(key)}`, 'PATCH', { label, path });
export const removeModelLocation = (key: string) =>
  send<ModelLocations>(`/model-locations/${encodeURIComponent(key)}`, 'DELETE');
export const setModelLocationDefaults = (defaults: Partial<Record<ModelFormat, string>>) =>
  send<ModelLocations>('/model-locations/defaults', 'PUT', defaults);

/** One directory as the location picker shows it. `blocked`, when set, is
 *  why the directory cannot be a location; `writable` whether a folder can be
 *  made in it. System directories are not listed at all. */
export interface FolderListing {
  path: string;
  /** Empty at /. */
  parent: string;
  writable: boolean;
  blocked?: string;
  folders: { name: string; path: string; blocked?: string }[];
  /** Mounted filesystems that could hold models, / first. */
  disks: { mount: string; device: string; fstype: string; system: boolean;
    free_bytes: number; total_bytes: number }[];
}

export const browseFolders = (path: string) =>
  get<FolderListing>(`/model-locations/browse?path=${encodeURIComponent(path)}`);

/** A location's name for people: its label, else 主要位置 for the primary,
 *  else its path. */
export function locationName(loc: Pick<ModelLocation, 'label' | 'primary' | 'path'>): string {
  return loc.label || (loc.primary ? '主要位置' : loc.path);
}

/** A model file's name without the location macro in front, for display. */
export function withinLocation(filename: string): string {
  return filename.replace(/^\$\{models-dir(?:-[2-5])?\}\//, '');
}
export const saveSettings = (values: Record<string, number>) =>
  send<Setting[]>('/settings', 'PUT', values);
export const fetchMachine = () =>
  get<{ paths: MachinePath[]; units: MachineUnit[] }>('/machine');

export const fetchModelSpec = (id: string) =>
  get<ModelSpec>(`/models/${encodeURIComponent(id)}/spec`);
/** What one GGUF says its publisher recommends, read from the file's own
 *  header. Empty for a model converted without a generation_config.json. */
export const fetchRecommendedSampling = (file: string) =>
  get<{ sampling: Record<string, number> }>(
    `/models/recommended?file=${encodeURIComponent(file)}`);
export const unloadModel = (id: string) =>
  send<{ ok: boolean }>(`/models/${encodeURIComponent(id)}/unload`, 'POST');

// ---------------------------------------------------------------------------
// Conversation history
// ---------------------------------------------------------------------------

export interface ChatSummary {
  id: number;
  title: string;
  model: string;
  pinned: number;
  created_at: number;
  updated_at: number;
  message_count: number;
}

export interface StoredChat {
  id: number;
  title: string;
  model: string;
  params: Partial<ChatParams>;
  messages: (ChatMessage & Record<string, unknown>)[];
}

export const fetchChats = (q = '') =>
  get<ChatSummary[]>(`/chats${q ? `?q=${encodeURIComponent(q)}` : ''}`);
export const fetchChat = (id: number) => get<StoredChat>(`/chats/${id}`);
export const saveChat = (payload: {
  id: number | null; model: string; params: ChatParams;
  messages: unknown[]; title?: string;
}) => send<{ id: number }>('/chats', 'POST', payload);
export const patchChat = (id: number, patch: { title?: string; pinned?: boolean }) =>
  send<{ ok: boolean }>(`/chats/${id}`, 'PATCH', patch);
export const deleteChat = (id: number) => send<{ ok: boolean }>(`/chats/${id}`, 'DELETE');

// ---------------------------------------------------------------------------
// The filesystem
//
// Started as ComfyUI's model folders, which have no API of their own: ComfyUI
// can list what it found but has no way to be given anything, so a checkpoint
// meant a shell on the machine. It now reaches whatever the backend is
// configured to expose, which by default is those folders plus the home
// directory.
//
// These routes take a session cookie only -- an API key is refused with 403.
// The key is meant to be pasted into a chat client and travels; one that also
// opened a file browser would hand out more than whoever minted it intended.
// ---------------------------------------------------------------------------

export interface FsRoot {
  key: string;
  label: string;
  note: string;
  path: string;
  exists: boolean;
  /** Which strip of the picker this belongs on: ComfyUI's trees, or the
   *  machine's own directories. Six buttons in one row read as one list. */
  group: 'llm' | 'comfy' | 'other';
  /** Not assumed: ComfyUI's directories are created by a container running as
   *  root while the console is not, and a root may be declared read-only. An
   *  interface that offers an upload button over a directory it cannot write
   *  is worse than one that explains itself. */
  writable: boolean;
}

export interface FsEntry {
  name: string;
  /** `other` is a device, socket or broken symlink. Listed rather than hidden,
   *  so the view agrees with `ls`, but nothing will open it. */
  kind: 'dir' | 'file' | 'other';
  /** What the preview panel should draw, decided by the server so that one
   *  list of extensions governs both this and which files get a thumbnail.
   *  Null means there is nothing to show. */
  media: 'image' | 'video' | 'audio' | 'text' | 'model' | null;
  /** Null for a directory. Its size on disk is its own inode, which is never
   *  what anybody means; the real number is a separate request. */
  size: number | null;
  modified: number;
  /** An upload that has not finished. Listed rather than hidden, so a transfer
   *  interrupted yesterday is visible today. */
  partial: boolean;
  hidden: boolean;
}

export interface FsListing {
  entries: FsEntry[];
  /** How many matched, which is not how many were sent. Always present, so the
   *  count can be shown when nothing was truncated too. */
  total: number;
  truncated: boolean;
  /** Whether this exact directory takes writes, which is not the same as the
   *  root taking them -- ComfyUI creates subdirectories as root. */
  writable: boolean;
  free: number;
  readonly_root: boolean;
}

/** What a file says about itself without being read: a model header, the first
 *  page of text, or an honest nothing for a 20 GB video. */
export interface FsTensor {
  name: string;
  dtype: string;
  /** Row-major, the way a model card writes it -- GGUF stores the reverse and
   *  the server flips it before sending. */
  shape: number[];
  params: number;
  /** safetensors states this in its header; GGUF does not, so it is absent
   *  rather than derived from dtype and shape. */
  bytes?: number;
  offset?: number;
}

export type FsPeek =
  | {
      kind: 'model'; size: number; format: 'safetensors';
      tensors: FsTensor[];
      truncated: boolean; count: number; parameters: number;
      metadata: Record<string, unknown> | null;
    }
  | {
      kind: 'model'; size: number; format: 'gguf'; version: number;
      count: number; metadata: Record<string, unknown>;
      /** The tensor directory that follows the metadata block. The metadata
       *  says which architecture; only these say what was done to each layer,
       *  which is where a mixed quantisation is visible at all. */
      tensors: FsTensor[]; truncated: boolean;
    }
  | { kind: 'text'; size: number; text: string; truncated: boolean; language: string }
  | { kind: 'binary'; size: number }
  | { kind: 'unreadable'; size: number; detail: string };

const fsQuery = (root: string, path: string, name?: string) =>
  `root=${encodeURIComponent(root)}&path=${encodeURIComponent(path)}`
  + (name === undefined ? '' : `&name=${encodeURIComponent(name)}`);

export const fetchFsRoots = () => get<{ roots: FsRoot[] }>('/fs/roots');

/** A whole text file, for the editor. Distinct from fetchFsPeek, which returns
 *  a truncated head: saving a prefix back would delete everything after it. */
export interface FsText {
  text: string;
  size: number;
  /** Passed back on save so a file changed underneath the editor is refused
   *  rather than silently overwritten. */
  mtime: number;
  language: string;
  writable: boolean;
}

export const fetchFsText = (root: string, path: string, name: string) =>
  get<FsText>(`/fs/text?${fsQuery(root, path, name)}`);

export const saveFsText = (
  root: string, path: string, name: string, text: string, mtime: number | null,
) => send<{ ok: boolean; size: number; mtime: number }>(
  `/fs/text?${fsQuery(root, path, name)}`, 'POST', { text, mtime });


/**
 * One directory.
 *
 * `query` filters on the server rather than here, which matters exactly when
 * the directory is big enough for the listing to be truncated: a name that
 * sorts at position 19000 of 20000 is still findable, and filtering what
 * arrived would only ever search the first three thousand.
 */
export const fetchFsListing = (root: string, path: string, hidden = false, query = '') =>
  get<FsListing>(
    `/fs?${fsQuery(root, path)}&hidden=${hidden}&query=${encodeURIComponent(query)}`);

/** Recursive size of one directory, asked for one at a time. The listing used
 *  to answer this for every subdirectory at once, which over a home directory
 *  walks the whole disk on every navigation step. */
/**
 * Where an absolute path lands: which root, and where inside it.
 *
 * Resolved on the server rather than by matching prefixes here, because what
 * the address bar submits is whatever was pasted out of a terminal: `~` has to
 * expand against the backend's user, `..` has to collapse before anything is
 * compared, and a symlink has to be followed before the deny list applies.
 *
 * `name` is empty for a directory and set when the path named a file, so that
 * typing a checkpoint's full path lands on its folder with it ready to open.
 */
export const locateFsPath = (path: string) =>
  get<{ root: string; path: string; name: string }>(
    `/fs/locate?path=${encodeURIComponent(path)}`);

export const fetchFsSize = (root: string, path: string, name: string) =>
  get<{ files: number; bytes: number }>(`/fs/size?${fsQuery(root, path, name)}`);

export const fetchFsPeek = (root: string, path: string, name: string) =>
  get<FsPeek>(`/fs/peek?${fsQuery(root, path, name)}`);

/**
 * URL for the bytes themselves.
 *
 * A URL rather than a fetch because this is what goes into `src` on an `<img>`
 * or a `<video>`: the browser does its own ranged requests from there, which is
 * the only way a scrubber works. `download` forces an attachment for the types
 * the server would otherwise serve inline.
 */
export const fsRawUrl = (root: string, path: string, name: string, download = false) =>
  `${BASE}/fs/raw?${fsQuery(root, path, name)}&download=${download}`;

/**
 * URL for a 320 px WebP of an image, made once on the server and cached.
 *
 * A grid of ComfyUI's outputs is forty 1 MB PNGs; the thumbnails are 3-4 KB
 * each. Over the LAN that is a nicety, over Tailscale it is the difference
 * between a gallery and a progress bar.
 */
export const fsThumbUrl = (root: string, path: string, name: string) =>
  `${BASE}/fs/thumb?${fsQuery(root, path, name)}`;

export const createFsFolder = (root: string, path: string, name: string) =>
  send<{ ok: boolean }>(`/fs/folder?${fsQuery(root, path, name)}`, 'POST');

export const renameFsEntry = (root: string, path: string, name: string, to: string) =>
  send<{ ok: boolean; name: string }>(
    `/fs/rename?${fsQuery(root, path, name)}&to=${encodeURIComponent(to)}`, 'POST');

export const moveFsEntry = (
  root: string, path: string, name: string, toRoot: string, toPath: string,
) =>
  send<{ ok: boolean; name: string }>(
    `/fs/move?${fsQuery(root, path, name)}`
    + `&to_root=${encodeURIComponent(toRoot)}&to_path=${encodeURIComponent(toPath)}`, 'POST');

export const deleteFsEntry = (root: string, path: string, name: string, partial = false) =>
  send<{ ok: boolean; freed: number }>(
    `/fs?${fsQuery(root, path, name)}&partial=${partial}`, 'DELETE');

/**
 * Chunk size. Large enough that a 20 GB model is ~1250 requests rather than
 * 20000, small enough that a dropped connection costs a second of transfer
 * rather than a minute.
 */
const UPLOAD_CHUNK = 16 * 1024 * 1024;

/**
 * Send one file, resuming whatever the server already holds.
 *
 * Chunked rather than one long PUT for two reasons, and progress is only the
 * second of them. A single streamed body gives no way back from a dropped
 * connection: an upload that dies at 19 GB starts again at zero. Here the
 * server owns the count -- every chunk carries the offset it believes it is
 * writing at, and a mismatch comes back as a 409 carrying the true length, so
 * recovery is an ordinary request rather than a special case.
 */
export async function uploadFsFile(
  root: string,
  path: string,
  file: File,
  onProgress: (sent: number) => void,
  signal?: AbortSignal,
): Promise<void> {
  const query = fsQuery(root, path, file.name);

  const head = await get<{ offset: number; exists: boolean }>(`/fs/offset?${query}`);
  if (head.exists) throw new Error('同名檔案已存在');

  let offset = head.offset;
  onProgress(offset);

  while (offset < file.size) {
    const end = Math.min(offset + UPLOAD_CHUNK, file.size);
    const res = await fetch(
      `${BASE}/fs/upload?${query}&offset=${offset}&total=${file.size}`,
      { method: 'PUT', body: file.slice(offset, end), signal },
    );

    if (res.status === 409) {
      const body = await res.json().catch(() => ({}));
      // The server disagrees about how much it has. Its number is the true
      // one; adopting it is the whole recovery path.
      if (typeof body.expected === 'number') {
        offset = body.expected;
        onProgress(offset);
        continue;
      }
      throw new Error(body.detail ?? '同名檔案已存在');
    }
    if (!res.ok) {
      const body = await res.json().catch(() => ({ detail: res.statusText }));
      throw new Error(body.detail ?? `上傳失敗（${res.status}）`);
    }

    const body = await res.json();
    offset = typeof body.offset === 'number' ? body.offset : end;
    onProgress(offset);
  }
}

// Quantisation: a bf16 safetensors directory turned into a smaller one on
// disk, by auto-round in a container derived from the vLLM image.
export interface QuantTool {
  vendor: string;
  base: string;
  image: string;
  /** absent, building, ready, error, no-base (vLLM not installed), unsupported */
  state: string;
  message: string;
}

export interface QuantScheme {
  key: string;
  label: string;
  family: 'safetensors' | 'gguf';
  suffix: string;
  /** The output's size against the bf16 source. */
  shrink: number;
  /** Runs the calibration-driven optimisation, which is where the time goes. */
  tuned: boolean;
  note: string;
}

export interface QuantJob {
  id: string;
  source: string;
  output: string;
  scheme: string;
  family: string;
  speed: string;
  card: number;
  state: 'running' | 'done' | 'error' | 'cancelled';
  blocks_done: number;
  blocks_total: number;
  message: string;
  log: string[];
  source_bytes: number;
  started_at: number;
  finished_at: number;
}

export interface QuantPage {
  tools: QuantTool[];
  schemes: QuantScheme[];
  speeds: string[];
  jobs: QuantJob[];
}

export const fetchQuant = () => get<QuantPage>('/quant');
export const buildQuantTool = (vendor: string) => send<QuantTool>('/quant/tool', 'POST', { vendor });
export const startQuant = (source: string, scheme: string, speed: string, card: number) =>
  send<QuantJob>('/quant', 'POST', { source, scheme, speed, card });
export const cancelQuant = (id: string) => send<{ ok: boolean }>(`/quant/${id}/cancel`, 'POST', {});

// ---------------------------------------------------------------------------
// Benchmark (跑分)
//
// Mirrors internal/api/bench.go and the bench types in internal/schema. While
// a run is draining or running, /v1 answers 503 for everyone, so the status
// endpoint is open to every signed-in user (the banner reads it); the rest is
// for the administrator.
// ---------------------------------------------------------------------------

export type BenchTier = 'quick' | 'full' | 'custom';

/** What a run measures: a tier, or for 'custom' the cases picked and how
 *  often each repeats (1 once, 0 as the full tier does). */
export interface BenchChoice {
  tier: BenchTier;
  cases?: string[];
  repeats?: number;
}
export type BenchState = 'idle' | 'draining' | 'running' | 'done' | 'failed' | 'cancelled';

/** What the confirmation shows before a run starts. */
export interface BenchPlan {
  model: string;
  name: string;
  engine: string;
  tier: BenchTier;
  /** Case ids that will run; depths past the model's context are left out. */
  cases: string[];
  /** Case ids left out, as "id: reason". */
  skipped: string[];
  /** Models llama-swap will unload to load this one. */
  unloads: string[];
  /** Already running: no cold start. */
  loaded: boolean;
  /** Tokens one request may use, which decides the depths run; 0 unknown. */
  context: number;
  /** The running engine reported `context`, rather than the launch command. */
  context_served: boolean;
  estimated_s: number;
  /** Outside requests running now. */
  in_flight: number;
  /** A ComfyUI job is queued or running on these cards. */
  comfy_busy: boolean;
}

export interface BenchCaseResult {
  case_id: string;
  ttft_ms: number;
  prompt_tps: number;
  /** Per stream; the mean across streams when there are several. */
  gen_tps: number;
  /** Several streams summed. */
  total_gen_tps?: number;
  /** Speculative decoding acceptance, 0-1, when the engine reports it. */
  accept_rate?: number;
  gen_tps_stdev: number;
  samples: number;
  /** Mean tokens actually generated. */
  output_tokens: number;
  ignore_eos: boolean;
}

export interface BenchProgress {
  state: BenchState;
  /** Set once the run is saved. */
  run_id?: number;
  model?: string;
  tier?: BenchTier;
  /** A custom run's picks, as it was asked for. */
  cases?: string[];
  repeats?: number;
  started_at?: number;
  /** The case running now. */
  case?: string;
  done: number;
  total: number;
  /** Outside requests still running, while draining. */
  in_flight: number;
  /** When /v1 is expected back, unix seconds. */
  resume_at?: number;
  /** What it is doing, in Chinese. */
  message?: string;
  error?: string;
  elapsed_s?: number;
  results: BenchCaseResult[] | null;
  /** Cases left out so far, as "id: reason". */
  skipped?: string[];
  /** The drain has waited past its limit; it cancels itself after a grace
   *  unless forced or cancelled. */
  drain_timed_out?: boolean;
}

export interface BenchRunRow {
  id: number;
  model: string;
  name: string;
  engine: string;
  tier: BenchTier;
  started_at: number;
  duration_s: number;
  /** Single stream at 1k depth: the headline numbers. */
  gen_tps_1k: number | null;
  ttft_ms_1k: number | null;
  /** Equal hashes: the same parameters. */
  tuning_hash: string;
}

export interface BenchEngineRef { key: string; version: string; image?: string }

export interface BenchModelRef {
  format: string;
  repo?: string;
  revision?: string;
  file?: string;
  sha256?: string;
  quant: string;
}

/** The normalised parameters. Kept loose: the parameter diff flattens it to
 *  dotted paths rather than reading fields by name, so a field the backend
 *  adds shows up without a change here. */
export interface BenchTuning {
  context_length: number;
  [key: string]: unknown;
}

export interface BenchSubmission {
  schema: string;
  client: { name: string; version: string };
  suite: { id: string; version: string };
  hardware: {
    gpu: { vendor: string; model: string; vram_mib: number; count: number; pcie?: string };
    cpu: { model: string };
    ram_mib: number;
  };
  engine: BenchEngineRef;
  model: BenchModelRef;
  tuning: BenchTuning;
  /** Names only, never values. */
  unrecognized_flags: string[] | null;
  results: BenchCaseResult[] | null;
  /** Lists are one entry per card the model uses, null where that card
   *  does not report it; a list no card reports is absent. All but the
   *  peaks cover the measuring only, the load not included. */
  resources: {
    vram_peak_mib: number[] | null;
    vram_loaded_mib?: (number | null)[];
    ram_peak_mib: number;
    power_avg_w?: (number | null)[];
    power_max_w?: (number | null)[];
    temp_max_c?: (number | null)[];
    clock_avg_mhz?: (number | null)[];
    energy_per_token_j?: number;
  };
  run: {
    started_at: string;
    duration_s: number;
    tier: BenchTier;
    cold_start_s?: number;
    external_paused: boolean;
    clean: boolean;
  };
}

/** A saved run in full. `command` is the launch command as it was; it never
 *  leaves the machine (the export drops it). */
export interface BenchRun extends BenchRunRow {
  command: string;
  submission: BenchSubmission;
}

export const benchPlan = (model: string, choice: BenchChoice) => {
  const q = new URLSearchParams({ model, tier: choice.tier });
  if (choice.tier === 'custom') {
    q.set('cases', (choice.cases ?? []).join(','));
    q.set('repeats', String(choice.repeats ?? 0));
  }
  return get<BenchPlan>(`/bench/plan?${q}`);
};
export const startBench = (model: string, choice: BenchChoice, force = false) =>
  send<BenchProgress>('/bench/run', 'POST', { model, ...choice, ...(force ? { force } : {}) });
export const benchStatus = () => get<BenchProgress>('/bench/status');
export const cancelBench = () => send<BenchProgress>('/bench/cancel', 'POST');
export const benchRuns = () => get<BenchRunRow[]>('/bench/runs');
export const benchRun = (id: number) => get<BenchRun>(`/bench/runs/${id}`);
export const benchExportUrl = (id: number) => `${BASE}/bench/runs/${id}/export`;
/** A link rather than a fetch: the server sends it as an attachment, so the
 *  browser's own download takes the file name the server gives it. */
export function exportBenchRun(id: number): void {
  const link = document.createElement('a');
  link.href = benchExportUrl(id);
  link.download = '';
  document.body.appendChild(link);
  link.click();
  link.remove();
}
/** Tolerates an empty body: the contract names no response for a delete, and
 *  a 204 has nothing for `res.json()` to read. */
export async function deleteBenchRun(id: number): Promise<void> {
  const path = `/bench/runs/${id}`;
  const res = await fetch(`${BASE}${path}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await failure(res, path));
}
