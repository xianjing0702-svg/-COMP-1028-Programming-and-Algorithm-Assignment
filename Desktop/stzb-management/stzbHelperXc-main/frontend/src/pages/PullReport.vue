<template>
  <div class="page-pull">
    <div class="pc-head">
      <div>
        <div class="pc-title">战报拉取</div>
        <div class="pc-sub">按日期区间往前翻历史、按天入库；自动拆分日库、战报库对账、自动上传都在这一页</div>
      </div>
    </div>

    <n-card class="fe-dash" embedded>
      <div class="fe-dash-title">
        <n-icon size="18"><RefreshCw /></n-icon>
        <span>战报拉取</span>
      </div>

      <div class="fe-dash-status" :class="{ on: pullRunning }">
        <div class="fe-dash-status-left">
          <div class="fe-dash-run">
            <span class="fe-dot" :class="{ on: pullRunning }"></span>
            {{ pullRunning ? '采集中' : '已停止' }}
          </div>
          <div class="fe-dash-rate">拉取速度：<strong>{{ rateText }}</strong> 封/秒</div>
        </div>
        <div class="fe-dash-badge">
          <n-icon size="20"><RefreshCw /></n-icon>
        </div>
      </div>

      <n-grid :cols="3" :x-gap="12" style="margin-top: 14px;">
        <n-grid-item>
          <div class="fe-stat">
            <div class="fe-stat-label">已入库</div>
            <div class="fe-stat-value">{{ pullStats.reports }} <small>封</small></div>
          </div>
        </n-grid-item>
        <n-grid-item>
          <div class="fe-stat">
            <div class="fe-stat-label">待合并</div>
            <div class="fe-stat-value">{{ pullStats.pending }} <small>封</small></div>
          </div>
        </n-grid-item>
        <n-grid-item>
          <div class="fe-stat">
            <div class="fe-stat-label">本次新增</div>
            <div class="fe-stat-value">{{ pullStats.added }} <small>封</small></div>
          </div>
        </n-grid-item>
      </n-grid>

      <div class="fe-times">
        <div>
          <div class="fe-times-label">最新入库</div>
          <div class="fe-times-value">{{ pullProgress?.latest_text || '—' }}</div>
        </div>
        <div style="text-align: right;">
          <div class="fe-times-label">目标截止</div>
          <div class="fe-times-value">{{ fmtTs(pullCutoffTs) }}</div>
        </div>
      </div>

      <div class="fe-progress">
        <div class="progress-head">
          <span>时间进度</span>
          <span>{{ progressPct }}%</span>
        </div>
        <n-progress
          type="line"
          :percentage="progressPct"
          :height="8"
          :show-indicator="false"
          :color="pullRunning ? '#7fb6e8' : '#9aa4ad'"
        />
      </div>

      <div class="fe-meta-row">
        <div class="fe-meta">
          <span class="fe-meta-label">游戏进程</span>
          <span class="fe-meta-value">MuMu 模拟器 · 127.0.0.1:7555</span>
        </div>
        <div class="fe-meta">
          <span class="fe-meta-label">日期区间</span>
          <n-date-picker v-model:value="pullStartDay" type="date" size="small" placeholder="开始日期"
            style="width: 140px;" />
          <span class="fe-meta-arrow">→</span>
          <n-date-picker v-model:value="pullEndDay" type="date" size="small" placeholder="结束日期"
            style="width: 140px;" />
        </div>
        <div class="fe-meta">
          <span class="fe-meta-label">翻页速度</span>
          <n-select v-model:value="pullSpeedLevel" size="small" :options="pullSpeedOptions" style="width: 220px;"
            :loading="pullSpeedBusy" @update:value="changePullSpeed" />
        </div>
      </div>

      <div class="fe-actions">
        <n-button type="primary" size="large" :loading="pullBusy" :disabled="pullRunning" @click="startPull">
          开始拉取
        </n-button>
        <n-button size="large" :disabled="!pullRunning" @click="stopPull">停止</n-button>
      </div>

      <div class="progress-foot">
        已入库 {{ pullStats.reports }} 封 · 最新入库 {{ pullProgress?.latest_text || '—' }}
        <span v-if="pullProgress?.position_text"> · 本轮已翻到 {{ pullProgress.position_text }}</span>
        <span v-if="pullRangeText"> · 上次范围 {{ pullRangeText }}</span>
        <span v-if="pullProgress?.updated"> · 最近合并 {{ pullProgress.updated }}</span>
      </div>

      <n-alert v-if="!pullRunning && pullProgressText" type="default" style="margin-top: 12px;">
        {{ pullProgressText }}
      </n-alert>
    </n-card>


    <n-card title="极速导入（缓存回放）" embedded>
      <n-space vertical :size="12">
        <div class="row-line">
          <n-button size="small" type="primary" :loading="importBusy" @click="runFastImport">导入缓存</n-button>
          <n-button size="small" secondary :loading="cacheBusy" @click="refreshCache">刷新缓存</n-button>
          <span class="row-label" v-if="cacheInfo">缓存 {{ cacheInfo.files }} 段 · {{ cacheInfo.total_mb.toFixed(1) }} MB · 待导入 {{ cacheInfo.pending_mb.toFixed(1) }} MB</span>
        </div>
        <div class="hint">常驻抓包全天把游戏回包落盘；这里按帧回放并合并进主库，速度是实时翻页的几十倍。缓存为空说明助手启动后还没抓到新包。</div>
        <div class="result-text" v-if="importResult">{{ importResult }}</div>
      </n-space>
    </n-card>

    <n-card title="每天自动拉取" embedded>
      <n-space vertical :size="12">
        <div class="row-line">
          <n-switch v-model:value="dailyPull.enabled" size="small" />
          <n-input v-model:value="dailyPull.times[0]" size="small" placeholder="12:00" style="width: 80px;" />
          <n-input v-model:value="dailyPull.times[1]" size="small" placeholder="00:00" style="width: 80px;" />
          <span class="row-label">回溯</span>
          <n-input-number v-model:value="dailyPull.days_back" size="small" :min="1" :max="7" style="width: 72px;" />
          <span class="row-label">天</span>
          <n-button size="small" secondary @click="saveDailyPull">保存</n-button>
        </div>
        <div class="hint">到点自动抓「今天 → N 天前」，抓完自动停；两个时间点都填就一天跑两次（例如 12:00 和 00:00）。</div>
        <div class="result-text" v-if="dailyPull.next_run">
          上次 {{ dailyPull.last_run || '未跑过' }}
          <span v-if="dailyPull.last_error" class="pc-bad"> · 上次失败：{{ dailyPull.last_error }}</span>
          · 下次 {{ dailyPull.next_run }}
        </div>
      </n-space>
    </n-card>

    <n-card title="按日期拆分日库" embedded>
      <n-space vertical :size="12">
        <div class="row-line">
          <n-date-picker v-model:value="splitStart" type="date" size="small" placeholder="开始日期" style="width: 140px;" />
          <span class="row-label">→</span>
          <n-date-picker v-model:value="splitEnd" type="date" size="small" placeholder="结束日期" style="width: 140px;" />
          <n-button size="small" secondary :loading="splitBusy" @click="runSplit">开始拆分</n-button>
        </div>
        <div class="hint">抓到新战报后会自动按本机自然日归进 11月X号.db，15 号和 16 号不会混；这里可以手动补拆一段时间。</div>
        <div class="result-text" v-if="splitResult" style="white-space: pre-wrap">{{ splitResult }}</div>
      </n-space>
    </n-card>

    <n-card title="周报库" embedded>
      <n-space vertical :size="12">
        <div class="row-line">
          <n-input v-model:value="weekInput" size="small" placeholder="1,2（留空=全部）" style="width: 160px;" />
          <n-button size="small" secondary :loading="weekBusy" @click="rebuildWeeks">重建周库</n-button>
        </div>
        <div class="hint">weekN.db = 某一周 7 天合并出来的库，出周报用它；程序每 10 分钟自动刷新「当前周 + 上一周」。</div>
        <div class="result-text" v-if="weekResult" style="white-space: pre-wrap">{{ weekResult }}</div>
      </n-space>
    </n-card>

    <n-card title="战报库对账" embedded>
      <n-space vertical :size="12">
        <div class="row-line">
          <span class="row-text">
            reports {{ reportSync.reports || 0 }} 条 · battle_report {{ reportSync.battle_reports || 0 }} 条
            <span v-if="reportSync.missing > 0" class="pc-bad"> · 缺 {{ reportSync.missing }} 条</span>
            <span v-else class="pc-ok"> · 已同步</span>
            <span v-if="reportSync.no_hero > 0" class="pc-warn"> · {{ reportSync.no_hero }} 条缺武将字段</span>
          </span>
          <n-button size="small" secondary @click="loadReportSync">刷新</n-button>
          <n-button size="small" type="primary" :loading="reportSyncBusy" @click="syncReportTables">立即对账</n-button>
        </div>
        <div class="hint">采集每 120 秒自动对账一次，程序每 60 秒兜底一次；这里可以手动补齐并回填武将字段。</div>
      </n-space>
    </n-card>

    <n-card title="自动上传服务器" embedded>
      <n-space vertical :size="12">
        <div class="row-line">
          <span class="row-text">
            {{ autoSync.enabled ? (autoSync.running ? '上传中…' : '已开启') : '未开启' }}
            · 区服 {{ autoSync.region || '未设置' }}
            · 待传 {{ autoSync.pending || 0 }} · 已传 {{ autoSync.uploaded || 0 }}
            <span v-if="autoSync.last_success_at"> · 上次 {{ autoSync.last_success_at }}</span>
            <span v-if="autoSync.last_error" class="pc-bad"> · {{ autoSync.last_error }}</span>
          </span>
          <n-input v-model:value="regionInput" size="small" placeholder="区服，例如 X6167" style="width: 160px;" />
          <n-button size="small" type="primary" @click="saveRegion">保存区服</n-button>
          <n-button size="small" secondary @click="loadAutoSync">刷新状态</n-button>
          <n-button size="small" type="primary" :loading="autoSyncBusy" @click="uploadNow">立即上传</n-button>
        </div>
        <div class="hint" v-if="autoSync.needs_region">未设置区服时不会上传，避免区服之间混数据。</div>
      </n-space>
    </n-card>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  NAlert, NButton, NCard, NDatePicker, NGrid, NGridItem, NIcon, NInput, NInputNumber, NProgress, NSelect,
  NSpace, NSwitch, useMessage,
} from 'naive-ui'
import { RefreshCw } from 'lucide-vue-next'
import {
  PullCutoff, PullStop, PullStartRange, PullRangeText, SplitDaysToDbs, RebuildWeekDbs,
  GetAutoSyncStatus, TriggerAutoSyncNow, SetAutoSyncRegion,
  GetPullProgress, GetDailyPullConfig, SetDailyPullConfig,
  GetReportSyncStats, ReconcileReportTables,
  GetPullSpeed, SetPullSpeed,
  FastImportCache, CacheStats,
} from '../../wailsjs/go/main/App'

const router = useRouter()

/* ---- 极速导入 ---- */
const importBusy = ref(false)
const cacheBusy = ref(false)
const cacheInfo = ref(null)
const importResult = ref('')

async function refreshCache() {
  cacheBusy.value = true
  try {
    const raw = await CacheStats()
    cacheInfo.value = raw ? JSON.parse(raw) : null
  } catch (e) {
    cacheInfo.value = null
  } finally {
    cacheBusy.value = false
  }
}

async function runFastImport() {
  importBusy.value = true
  importResult.value = ''
  try {
    const raw = await FastImportCache()
    const res = raw ? JSON.parse(raw) : {}
    importResult.value = res.message || (res.ok ? '导入完成' : '导入失败')
    if (res.ok && res.added > 0) {
      nmessage.success(res.message)
      await refreshPullProgress()
      await loadReportSync()
    }
    await refreshCache()
  } catch (e) {
    importResult.value = '导入失败：' + e
  } finally {
    importBusy.value = false
  }
}
const nmessage = useMessage()

/* ---- 拉取战报 ---- */
const pullStartDay = ref(null)
const pullEndDay = ref(null)
const pullBusy = ref(false)
const pullCutoffTs = ref(0)
const pullRangeText = ref('')
const pullProgress = ref(null)
const pullSpeedLevel = ref('normal')
const PULL_SPEED_OPTIONS = [
  { label: '稳（700ms/页，约 45 页/分）', value: 'slow' },
  { label: '标准（350ms/页，约 90 页/分）', value: 'normal' },
  { label: '快（250ms/页，约 130 页/分）', value: 'fast' },
  { label: '极速（180ms/页，约 180 页/分）', value: 'turbo' }
]
const pullSpeedOptions = ref(PULL_SPEED_OPTIONS)
const pullSpeedBusy = ref(false)

const loadPullSpeed = async () => {
  try {
    const resp = await GetPullSpeed()
    const data = typeof resp === 'string' ? JSON.parse(resp) : resp
    const info = (data && data.data) || {}
    if (info.level) pullSpeedLevel.value = info.level
    const opts = (info.options || []).map(o => ({ label: o.label, value: o.key }))
    if (opts.length) pullSpeedOptions.value = opts
  } catch (e) { /* ignore */ }
}

const changePullSpeed = async level => {
  if (!level || level === 'custom') return
  pullSpeedBusy.value = true
  try {
    const res = await SetPullSpeed(level)
    if (typeof res === 'string' && res.trim() !== 'ok') nmessage.error(res)
    else nmessage.success('已切换翻页速度，引擎会在几秒内重启抓包进程生效')
  } catch (e) {
    nmessage.error('设置速度失败：' + (e.message || e))
  } finally {
    pullSpeedBusy.value = false
    await loadPullSpeed()
  }
}
let pullProgressTimer = null

const dayText = ts => {
  const d = new Date(ts)
  const p2 = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}`
}
const fmtTs = ts => {
  if (!ts) return '不限（翻到最早）'
  const d = new Date(ts * 1000)
  const p2 = n => String(n).padStart(2, '0')
  return `${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}`
}

/* 速度：按最近一次合并的新增条数做 2 分钟滑动平均 */
let rateSamples = []
const rateText = ref('0.0')
const sampleRate = n => {
  const now = Date.now()
  const value = Number(n) || 0
  rateSamples.push({ t: now, n: value })
  rateSamples = rateSamples.filter(s => now - s.t <= 130000)
  const first = rateSamples[0]
  if (!first || rateSamples.length < 2) { rateText.value = '0.0'; return }
  const dt = (now - first.t) / 1000
  if (dt < 20) { rateText.value = '0.0'; return }
  rateText.value = Math.max(0, (value - first.n) / dt).toFixed(1)
}

const pullRunning = computed(() => !!(pullProgress.value && pullProgress.value.running))
const pullStats = computed(() => {
  const p = pullProgress.value || {}
  return { reports: p.reports || 0, pending: p.pending || 0, added: p.added || 0 }
})

/* "11-23 19:57" → 秒级时间戳 */
const parseMd = text => {
  if (!text) return 0
  const m = String(text).match(/(\d{2})-(\d{2})\s+(\d{2}):(\d{2})/)
  if (!m) return 0
  const now = new Date()
  return new Date(now.getFullYear(), Number(m[1]) - 1, Number(m[2]), Number(m[3]), Number(m[4])).getTime() / 1000
}
const progressPct = computed(() => {
  const cutoff = Number(pullCutoffTs.value || 0)
  const p = pullProgress.value || {}
  const pos = parseMd(p.position_text)
  // 进度按「从库里的最新一封往回翻到截止」算：比「到现在」更贴近实际要翻的范围。
  const newest = parseMd(p.latest_text) || Date.now() / 1000
  if (!cutoff || !pos || newest <= cutoff) return 0
  if (pos <= cutoff) return 100
  const pct = ((newest - pos) / (newest - cutoff)) * 100
  return Math.max(0, Math.min(100, Math.round(pct)))
})

const refreshPullProgress = async () => {
  try {
    const resp = await GetPullProgress()
    const data = typeof resp === 'string' ? JSON.parse(resp) : resp
    pullProgress.value = (data && data.data) || null
    sampleRate(pullStats.value.reports)
  } catch (e) { /* ignore */ }
}
const pullProgressText = computed(() => {
  const p = pullProgress.value
  if (!p) return ''
  if (!p.reports && !p.position_text && !p.running) return ''
  const span = p.earliest_text && p.latest_text ? `${p.earliest_text} ~ ${p.latest_text}` : ''
  const parts = [`已入库 ${p.reports} 封`]
  if (p.latest_text) parts.push(`最新入库 ${p.latest_text}`)
  if (p.position_text) parts.push(`本轮已翻到 ${p.position_text}`)
  if (span) parts.push(`数据跨度 ${span}`)
  if (p.pending) parts.push(`待合并 ${p.pending} 封`)
  if (p.running) parts.push('采集中')
  return parts.join(' · ')
})
const loadPullMeta = async () => {
  try { pullCutoffTs.value = await PullCutoff() } catch (e) { pullCutoffTs.value = 0 }
  try { pullRangeText.value = await PullRangeText() } catch (e) { pullRangeText.value = '' }
}
const startPull = async () => {
  if (!pullStartDay.value || !pullEndDay.value) {
    nmessage.warning('请选择开始日期和结束日期')
    return
  }
  const startText = dayText(pullStartDay.value)
  const endText = dayText(pullEndDay.value)
  if (endText > startText) {
    nmessage.warning('结束日期要早于开始日期（先拉较新的一天，再往回翻）')
    return
  }
  pullBusy.value = true
  try {
    const res = await PullStartRange(startText, endText)
    if (String(res || '').trim() === 'ok' || String(res || '').startsWith('ok')) {
      nmessage.success('已开始拉取：' + startText + ' → ' + endText)
      rateSamples = []
      await loadPullMeta()
      await refreshPullProgress()
    } else {
      nmessage.error(res || '开始失败')
    }
  } catch (e) {
    nmessage.error('开始失败：' + e)
  } finally {
    pullBusy.value = false
  }
}
const stopPull = async () => {
  pullBusy.value = true
  try {
    const res = await PullStop()
    nmessage.info(res || '已停止')
    await refreshPullProgress()
  } catch (e) {
    nmessage.error('停止失败：' + e)
  } finally {
    pullBusy.value = false
  }
}

/* ---- 每天自动拉取 ---- */
const dailyPull = ref({ enabled: false, times: ['12:00', '00:00'], days_back: 2, last_run: '', last_at: '', next_run: '', last_error: '' })
const loadDailyPull = async () => {
  try {
    const resp = JSON.parse(await GetDailyPullConfig())
    if (resp && resp.data) dailyPull.value = { ...dailyPull.value, ...resp.data }
  } catch (e) { /* 旧版本没有这个绑定 */ }
}
const saveDailyPull = async () => {
  const d = dailyPull.value
  const times = (d.times || []).map(t => String(t || '').trim()).filter(Boolean)
  try {
    const resp = JSON.parse(await SetDailyPullConfig(!!d.enabled, times, Number(d.days_back)))
    if (resp && resp.code === 200) {
      nmessage.success(d.enabled ? `已开启：每天 ${times.join(' / ')} 自动拉取` : '已关闭自动拉取')
      await loadDailyPull()
    } else {
      nmessage.error((resp && resp.msg) || '保存失败')
    }
  } catch (e) {
    nmessage.error('保存失败：' + e)
  }
}

/* ---- 周报库 ---- */
const weekInput = ref('')
const weekBusy = ref(false)
const weekResult = ref('')

async function rebuildWeeks() {
  if (weekBusy.value) return
  weekBusy.value = true
  weekResult.value = ''
  try {
    const res = await RebuildWeekDbs((weekInput.value || '').trim())
    const text = String(res || '').trim()
    if (text.startsWith('fail') || text.includes('失败') || text.includes('不对')) {
      nmessage.error(text)
    } else {
      nmessage.success('周库已重建')
    }
    weekResult.value = text
  } catch (e) {
    nmessage.error(e?.message || String(e))
  } finally {
    weekBusy.value = false
  }
}

/* ---- 拆分日库 ---- */
const splitStart = ref(null)
const splitEnd = ref(null)
const splitBusy = ref(false)
const splitResult = ref('')
const runSplit = async () => {
  if (!splitStart.value || !splitEnd.value) {
    nmessage.warning('请选择起止日期')
    return
  }
  splitBusy.value = true
  splitResult.value = ''
  try {
    const res = await SplitDaysToDbs(dayText(splitStart.value), dayText(splitEnd.value))
    splitResult.value = res || ''
    if (String(res || '').startsWith('拆分失败')) nmessage.error(String(res))
    else nmessage.success('拆分完成')
  } catch (e) {
    splitResult.value = '拆分失败：' + e
    nmessage.error('拆分失败：' + e)
  } finally {
    splitBusy.value = false
  }
}

/* ---- 战报库对账 ---- */
const reportSync = ref({ reports: 0, battle_reports: 0, missing: 0, no_hero: 0, synced: true })
const reportSyncBusy = ref(false)
const loadReportSync = () => {
  GetReportSyncStats().then(res => {
    try {
      const parsed = typeof res === 'string' ? JSON.parse(res) : res
      if (parsed && parsed.data) reportSync.value = parsed.data
    } catch (e) { /* ignore */ }
  }).catch(() => {})
}
const syncReportTables = async () => {
  reportSyncBusy.value = true
  try {
    const res = await ReconcileReportTables()
    const parsed = typeof res === 'string' ? JSON.parse(res) : res
    if (parsed && parsed.code === 200) {
      nmessage.success(parsed.msg || '已同步')
      if (parsed.data) reportSync.value = parsed.data
    } else {
      nmessage.error((parsed && parsed.msg) || '同步失败')
    }
  } catch (e) {
    nmessage.error('同步失败：' + e)
  } finally {
    reportSyncBusy.value = false
  }
}

/* ---- 自动上传 ---- */
const autoSync = ref({ enabled: false, server: '', region: '', needs_region: false, running: false, pending: 0, failed: 0, uploaded: 0, last_success_at: '', last_error: '' })
const autoSyncBusy = ref(false)
const regionInput = ref('')
const loadAutoSync = async () => {
  try {
    const raw = await GetAutoSyncStatus()
    const resp = typeof raw === 'string' ? JSON.parse(raw || '{}') : (raw || {})
    const status = resp && resp.data ? resp.data : resp
    autoSync.value = {
      enabled: !!status.enabled, server: status.server || '', region: status.region || '',
      needs_region: !!status.needs_region, running: !!status.running,
      pending: status.pending || 0, failed: status.failed || 0, uploaded: status.uploaded || 0,
      last_success_at: status.last_success_at || '', last_error: status.last_error || '',
    }
    regionInput.value = status.region || ''
  } catch (e) {
    autoSync.value = { enabled: false, server: '', region: '', needs_region: false, running: false, pending: 0, failed: 0, uploaded: 0, last_success_at: '', last_error: '' }
  }
}
const saveRegion = async () => {
  const text = (regionInput.value || '').trim()
  if (!text) {
    nmessage.error('区服不能为空，例如 X6167')
    return
  }
  try {
    const raw = await SetAutoSyncRegion(text)
    let resp = raw
    try { resp = typeof raw === 'string' ? JSON.parse(raw) : raw } catch (e) {}
    if (resp && resp.code && resp.code !== 200) nmessage.error(resp.msg || '保存区服失败')
    else nmessage.success((resp && resp.msg) || '区服已保存')
  } catch (e) {
    nmessage.error('保存区服失败：' + e)
  } finally {
    await loadAutoSync()
  }
}
const uploadNow = async () => {
  autoSyncBusy.value = true
  try {
    const raw = await TriggerAutoSyncNow()
    let resp = raw
    try { resp = typeof raw === 'string' ? JSON.parse(raw) : raw } catch (e) {}
    if (resp && resp.code && resp.code !== 200) nmessage.error(resp.msg || '上传失败')
    else nmessage.success((resp && resp.msg) || '已触发上传')
  } catch (e) {
    nmessage.error('上传失败：' + e)
  } finally {
    autoSyncBusy.value = false
    await loadAutoSync()
  }
}

const goBack = () => router.push('/select-db')

onMounted(async () => {
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  pullStartDay.value = today.getTime()
  pullEndDay.value = today.getTime() - 3 * 86400000
  splitStart.value = today.getTime()
  splitEnd.value = today.getTime() - 6 * 86400000
  await loadPullMeta()
  loadDailyPull()
  loadReportSync()
  loadAutoSync()
  loadPullSpeed()
  refreshCache()
  refreshPullProgress()
  pullProgressTimer = setInterval(refreshPullProgress, 5000)
})
onUnmounted(() => {
  if (pullProgressTimer) clearInterval(pullProgressTimer)
})
</script>

<style scoped>
.page-pull {
  max-width: 1080px;
  margin: 0 auto;
  padding: 18px 20px 40px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.pc-head { display: flex; align-items: flex-start; justify-content: space-between; }
.pc-title { font-size: 20px; font-weight: 700; }
.pc-sub { margin-top: 4px; font-size: 12px; color: var(--color-text-secondary, #8a8f98); }

.progress-head {
  display: flex;
  justify-content: space-between;
  font-size: 13px;
  margin-bottom: 6px;
}
.progress-foot {
  margin-top: 8px;
  font-size: 12px;
  color: var(--color-text-secondary);
}
.hint { font-size: 12px; color: var(--color-text-secondary); }
.result-text { font-size: 12px; color: #2f9e6b; }
.row-line { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.row-label { font-size: 12px; color: var(--color-text-secondary, #8a8f98); }
.row-text { font-size: 13px; line-height: 1.6; }
.pc-bad { color: #e88080; }
.pc-ok { color: #63e2b7; }
.pc-warn { color: #f0a020; }

/* 主面板：与「自动录入战报」保持同一套视觉 */
.fe-dash { border-radius: 12px; }
.fe-dash-title { display: flex; align-items: center; gap: 8px; font-size: 15px; font-weight: 600; }
.fe-dash-status {
  margin-top: 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-radius: 10px;
  background: rgba(127, 182, 232, 0.10);
  border: 1px solid rgba(127, 182, 232, 0.25);
}
.fe-dash-status.on { background: rgba(127, 182, 232, 0.16); }
.fe-dash-run { display: flex; align-items: center; gap: 8px; font-size: 15px; font-weight: 600; }
.fe-dash-rate { margin-top: 6px; font-size: 13px; color: #6b7783; }
.fe-dash-rate strong { color: #2f7fe0; font-size: 15px; }
.fe-dot { width: 8px; height: 8px; border-radius: 50%; background: #9aa4ad; display: inline-block; }
.fe-dot.on { background: #38b06f; box-shadow: 0 0 0 3px rgba(56, 176, 111, 0.18); }
.fe-dash-badge {
  width: 38px; height: 38px; border-radius: 50%;
  display: flex; align-items: center; justify-content: center;
  background: rgba(127, 182, 232, 0.22);
}
.fe-stat { text-align: center; }
.fe-stat-label { font-size: 12px; color: #6b7783; }
.fe-stat-value { margin-top: 4px; font-size: 20px; font-weight: 600; }
.fe-stat-value small { font-size: 12px; color: #6b7783; margin-left: 2px; }
.fe-times {
  margin-top: 16px;
  display: flex; justify-content: space-between;
  padding-top: 12px; border-top: 1px solid rgba(128, 128, 128, 0.15);
}
.fe-times-label { font-size: 12px; color: #6b7783; }
.fe-times-value { margin-top: 4px; font-size: 20px; font-weight: 600; }
.fe-progress { margin-top: 12px; }
.fe-meta-row { margin-top: 14px; display: flex; gap: 24px; flex-wrap: wrap; align-items: center; }
.fe-meta { display: flex; align-items: center; gap: 8px; }
.fe-meta-label { font-size: 12px; color: #6b7783; }
.fe-meta-value { font-size: 13px; }
.fe-meta-arrow { color: #6b7783; }
.fe-actions { margin-top: 16px; display: flex; gap: 10px; }
.fe-actions .n-button { flex: 1; }
</style>
