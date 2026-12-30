<template>
  <section class="console">
    <div class="bar">
      <el-select
        v-model="id"
        :disabled="active"
        filterable
        remote
        :remote-method="search"
        @visible-change="(v: boolean) => v && search('')"
        placeholder="选择局域网服务器"
        class="node-picker"
        @change="clear"
      >
        <el-option
          v-for="n in nodes"
          :key="n.machine_id"
          :value="n.machine_id"
          :label="[n.ips?.[0], n.hostname, n.machine_id].filter(Boolean).join('  ·  ')"
        />
      </el-select>
      <el-select
        v-if="addresses.length > 1"
        :model-value="host"
        :disabled="active"
        aria-label="SSH 地址"
        class="address-picker"
        @change="selectedHost = $event"
      >
        <el-option v-for="address in addresses" :key="address" :value="address" />
      </el-select>
      <el-button v-if="assetError" @click="initTerminal">重试加载终端</el-button>
      <el-tag :type="ready ? 'success' : 'info'">{{ status }}</el-tag>
      <el-button v-if="target && !target.has_credentials" @click="drawer = true">去登记</el-button>
      <el-button
        v-else-if="!active"
        :disabled="!target || !host || !termLoaded"
        type="primary"
        @click="connect"
        >连接</el-button
      >
      <el-button v-else type="danger" plain @click="disconnect">断开</el-button>
    </div>
    <div class="title">
      <b>{{ host || 'SSH' }}</b>
      <span v-if="target?.hostname">　{{ target.hostname }}</span>
      <span v-if="message" role="status">　{{ message }}</span>
    </div>
    <div class="surface">
      <div ref="surface" class="terminal-viewport"></div>
    </div>
    <NodeDetailDrawer v-model="drawer" :node-id="id" @changed="load" />
  </section>
</template>
<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { loadTerminalAssets } from '@/utils/terminal'
import { fetchNode, fetchNodes } from '@/api'
import { getAuthToken } from '@/api/request'
import type { NodeView } from '@/types/api'
import NodeDetailDrawer from '@/components/NodeDetailDrawer.vue'
const termLoaded = ref(false)
const id = ref(String(useRoute().query.id || '')),
  nodes = ref<NodeView[]>([]),
  drawer = ref(false)
const target = computed(() => nodes.value.find((n) => n.machine_id === id.value))
const surface = ref<HTMLElement>(),
  active = ref(false),
  ready = ref(false),
  status = ref('未连接'),
  message = ref('')
const selectedHost = ref('')
const addresses = computed(() => [...new Set(target.value?.ips ?? [])].filter(Boolean))
const host = computed(() =>
  addresses.value.includes(selectedHost.value) ? selectedHost.value : (addresses.value[0] ?? ''),
)
let socket: WebSocket | undefined, term: any, fit: any, observer: ResizeObserver
let seq = 0
function search(q: string) {
  void load(q)
}
async function load(q?: string) {
  const index = ++seq
  try {
    const results = q === undefined && id.value
      ? [await fetchNode(id.value)]
      : (await fetchNodes({ q, page_size: 100 })).nodes
    if (index !== seq || active.value) return
    const keep = target.value
    nodes.value =
      q !== undefined && keep && !results.some((n) => n.machine_id === keep.machine_id)
        ? [keep, ...results]
        : results
  } catch (e) {
    if (index === seq && !active.value) message.value = String(e)
  }
}
function send(obj: unknown) {
  if (socket?.readyState === 1) socket.send(JSON.stringify(obj))
}
function clear() {
  term?.reset()
  selectedHost.value = ''
  message.value = ''
  status.value = '未连接'
}
function disconnect() {
  const old = socket
  socket = undefined
  old?.close()
  ready.value = active.value = false
  status.value = '已断开'
}
function connect() {
  const n = target.value
  const address = host.value
  if (!n?.has_credentials || !address || !termLoaded.value || active.value) return
  clear()
  selectedHost.value = address
  fit.fit()
  active.value = true
  status.value = '连接中'
  const ws = new WebSocket(
    (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/api/v1/terminal',
  )
  socket = ws
  ws.binaryType = 'arraybuffer'
  ws.onopen = () => {
    if (socket === ws)
      send({
        type: 'connect',
        token: getAuthToken(),
        machine: n.machine_id,
        host: address,
        rows: term.rows,
        cols: term.cols,
      })
  }
  ws.onmessage = (e) => {
    if (socket !== ws) return
    if (typeof e.data === 'string') {
      const m = JSON.parse(e.data)
      if (m.error) message.value = m.error
      if (m.connected) {
        status.value = '已连接'
        ready.value = true
        term.scrollToBottom()
        term.focus()
        send({ type: 'resize', rows: term.rows, cols: term.cols })
      }
    } else term.write(new Uint8Array(e.data))
  }
  ws.onerror = () => {
    if (socket === ws) message.value = '终端连接失败'
  }
  ws.onclose = () => {
    if (socket === ws) disconnect()
  }
}
function guard() {
  if (active.value && !window.confirm('断开当前 SSH 会话并离开？')) return false
  disconnect()
  return true
}
function unload(e: BeforeUnloadEvent) {
  if (active.value) {
    e.preventDefault()
    e.returnValue = ''
  }
}
onBeforeRouteLeave(guard)
onBeforeRouteUpdate((to) => {
  if (!guard()) return false
  clear()
  id.value = String(to.query.id || '')
  void load()
})
const assetError = ref(false)
onMounted(() => {
  void load()
  void initTerminal()
})
async function initTerminal() {
  assetError.value = false
  message.value = ''
  try {
    await loadTerminalAssets()
  } catch {
    assetError.value = true
    message.value = '终端资源加载失败'
    return
  }
  if (!surface.value) return
  term = new (window as any).Terminal({
    cursorBlink: true,
    fontSize: 15,
    lineHeight: 1.18,
    theme: { background: '#101827', foreground: '#dae6fa' },
  })
  fit = new (window as any).FitAddon.FitAddon()
  term.loadAddon(fit)
  term.open(surface.value)
  fit.fit()
  termLoaded.value = true
  term.onData((data: string) => {
    if (ready.value) send({ type: 'input', data })
  })
  term.onResize(({ rows, cols }: { rows: number; cols: number }) => {
    if (ready.value) send({ type: 'resize', rows, cols })
  })
  observer = new ResizeObserver(() => fit.fit())
  observer.observe(surface.value!)
  window.addEventListener('beforeunload', unload)
}
onBeforeUnmount(() => {
  disconnect()
  observer?.disconnect()
  term?.dispose()
  window.removeEventListener('beforeunload', unload)
})
</script>
<style scoped>
.console {
  height: 100%;
  display: flex;
  flex-direction: column;
}
.bar {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}
.node-picker {
  width: min(420px, 100%);
}
.address-picker {
  width: min(200px, 100%);
}
.title {
  background: #1d2c44;
  padding: 14px 20px;
  color: #d2e2fa;
  border-radius: 10px 10px 0 0;
  font-size: 14px;
  overflow-wrap: anywhere;
}
.surface {
  flex: 1;
  background: #101827;
  min-height: 0;
  padding: 14px;
  border-radius: 0 0 10px 10px;
  overflow: hidden;
}
.terminal-viewport {
  width: 100%;
  height: 100%;
}
</style>
