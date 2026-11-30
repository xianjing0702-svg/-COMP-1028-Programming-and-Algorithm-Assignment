<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { NButton, NDataTable, NEmpty, NSelect, NSpin, NModal, NInput, NInputNumber, NDatePicker, NSwitch, useMessage, useDialog } from 'naive-ui'
import { GetDbCatalog, GetDbList, GetWeekReport, GetWeekActiveScores, GetDaySummaries, DeleteDayData, SelectDb, CreateDb, MergeAllDbsToMaster, PullStop, PullCutoff, PullStartRange, PullRangeText, SplitDaysToDbs, GetAutoSyncStatus, TriggerAutoSyncNow, SetAutoSyncRegion, GetPullProgress, GetDailyPullConfig, SetDailyPullConfig, GetReportSyncStats, ReconcileReportTables } from '../../wailsjs/go/main/App'
import * as XLSX from 'xlsx'
import { exportWorkbook } from '@/utils/exportExcel'
import { Database, ChevronRight, ChevronLeft, RefreshCw, Plus, CalendarDays, Layers, BarChart3, GitMerge, Zap } from 'lucide-vue-next'

const router = useRouter()
const nmessage = useMessage()
const dialog = useDialog()

/* ---- 拉取战报：按日期区间，引擎按天入库 ---- */
const showPullModal = ref(false)
const pullStartDay = ref(null)
const pullEndDay = ref(null)
const pullBusy = ref(false)
const pullCutoffTs = ref(0)
const pullRangeText = ref('')
const pullProgress = ref(null)
let pullProgressTimer = null
const refreshPullProgress = async () => {
  try {
    const resp = await GetPullProgress()
    const data = typeof resp === 'string' ? JSON.parse(resp) : resp
    pullProgress.value = (data && data.data) || null
  } catch (e) { /* ignore */ }
}
const pullProgressText = computed(() => {
  const p = pullProgress.value
  if (!p) return ''
  if (!p.reports && !p.position_text && !p.running) return ''
  const span = p.earliest_text && p.latest_text ? `${p.earliest_text} ~ ${p.latest_text}` : ''
  const parts = [`已入库 ${p.reports} 封`]
  if (p.position_text) parts.push(`已拉到 ${p.position_text}`)
  if (span) parts.push(`跨度 ${span}`)
  if (p.pending) parts.push(`待合并 ${p.pending} 封`)
  if (p.running) parts.push('采集中')
  return parts.join(' · ')
})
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
const openPull = async () => {
  showPullModal.value = true
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  if (!pullStartDay.value) pullStartDay.value = today.getTime()
  if (!pullEndDay.value) pullEndDay.value = today.getTime() - 3 * 86400000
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
      try { pullCutoffTs.value = await PullCutoff() } catch (e) {}
      try { pullRangeText.value = await PullRangeText() } catch (e) {}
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
  } catch (e) {
    nmessage.error('停止失败：' + e)
  } finally {
    pullBusy.value = false
  }
}

/* ---- 按日期拆分日库 ---- */
const showSplitModal = ref(false)
const splitStart = ref(null)
const splitEnd = ref(null)
const splitBusy = ref(false)
const splitResult = ref('')
const openSplit = () => {
  showSplitModal.value = true
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  if (!splitStart.value) splitStart.value = today.getTime()
  if (!splitEnd.value) splitEnd.value = today.getTime() - 6 * 86400000
  splitResult.value = ''
}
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
    if (String(res || '').startsWith('拆分失败')) {
      nmessage.error(String(res))
    } else {
      nmessage.success('拆分完成')
      await loadCatalog()
    }
  } catch (e) {
    splitResult.value = '拆分失败：' + e
    nmessage.error('拆分失败：' + e)
  } finally {
    splitBusy.value = false
  }
}

/* ---- 自动上传状态 ---- */
const reportSync = ref({ reports: 0, battle_reports: 0, missing: 0, no_hero: 0, synced: true })
const reportSyncBusy = ref(false)

const loadReportSync = () => {
    GetReportSyncStats().then(res => {
        try {
            const parsed = typeof res === 'string' ? JSON.parse(res) : res
            if (parsed && parsed.data) reportSync.value = parsed.data
        } catch (e) { /* 忽略解析失败 */ }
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
        nmessage.error('同步失败: ' + e)
    } finally {
        reportSyncBusy.value = false
    }
}

const autoSync = ref({ enabled: false, server: '', region: '', needs_region: false, running: false, pending: 0, failed: 0, uploaded: 0, last_success_at: '', last_error: '' })
const autoSyncBusy = ref(false)
const regionInput = ref('')
const loadAutoSync = async () => {
  try {
    const raw = await GetAutoSyncStatus()
    const resp = typeof raw === 'string' ? JSON.parse(raw || '{}') : (raw || {})
    // GetAutoSyncStatus 返回 {code,msg,data}，真正的状态在 data 里。
    const status = resp && resp.data ? resp.data : resp
    autoSync.value = { enabled: !!status.enabled, server: status.server || '', region: status.region || '', needs_region: !!status.needs_region, running: !!status.running, pending: status.pending || 0, failed: status.failed || 0, uploaded: status.uploaded || 0, last_success_at: status.last_success_at || '', last_error: status.last_error || '' }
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
    if (resp && resp.code && resp.code !== 200) {
      nmessage.error(resp.msg || '保存区服失败')
    } else {
      nmessage.success((resp && resp.msg) || '区服已保存')
    }
  } catch (e) {
    nmessage.error('保存区服失败：' + e)
  } finally {
    await loadAutoSync()
  }
}
const dailyPull = ref({ enabled: false, times: ['12:00', '00:00'], days_back: 2, last_run: '', last_at: '', next_run: '', last_error: '' })

const loadDailyPull = async () => {
    try {
        const resp = JSON.parse(await GetDailyPullConfig())
        if (resp && resp.data) {
            dailyPull.value = { ...dailyPull.value, ...resp.data }
        }
    } catch (e) { /* 旧版本没有这个绑定 */ }
}

const saveDailyPull = async () => {
    const d = dailyPull.value
    const times = (d.times || []).map(t => String(t || '').trim()).filter(Boolean)
    const resp = JSON.parse(await SetDailyPullConfig(!!d.enabled, times, Number(d.days_back)))
    if (resp && resp.code === 200) {
        nmessage.success(d.enabled ? `已开启：每天 ${times.join(' / ')} 自动拉取` : '已关闭自动拉取')
        await loadDailyPull()
    } else {
        nmessage.error((resp && resp.msg) || '保存失败')
    }
}

const uploadNow = async () => {
  autoSyncBusy.value = true
  try {
    const raw = await TriggerAutoSyncNow()
    let resp = raw
    try { resp = typeof raw === 'string' ? JSON.parse(raw) : raw } catch (e) {}
    if (resp && resp.code && resp.code !== 200) {
      nmessage.error(resp.msg || '上传失败')
    } else {
      nmessage.success((resp && resp.msg) || '已触发上传')
    }
  } catch (e) {
    nmessage.error('上传失败：' + e)
  } finally {
    autoSyncBusy.value = false
    await loadAutoSync()
  }
}

const catalog = ref([])
const loading = ref(false)
const selecting = ref(false)
const selectedName = ref('')

// -1 = 周列表（第一层），0/1/2/3 = 该周里的日期（第二层）
const activeWeek = ref(-1)
const expandedDay = ref('')

const showCreateModal = ref(false)
const newDbName = ref('')
const creating = ref(false)

// 开服第一天可以自己选，默认 11月9号；第 1 天 = 开服当天，每 7 天一周
const SEASON_START_KEY = 'stzb_season_start_v1'
const DEFAULT_SEASON_START = new Date(2026, 10, 9)
const WEEK_DAYS = 7
const MIN_WEEKS = 3

const seasonStartTs = ref(DEFAULT_SEASON_START.getTime())
try {
    const saved = Number(localStorage.getItem(SEASON_START_KEY))
    if (saved > 0) seasonStartTs.value = saved
} catch (e) {
    // localStorage 不可用就用默认值
}

const seasonStart = computed(() => {
    const d = new Date(seasonStartTs.value)
    return new Date(d.getFullYear(), d.getMonth(), d.getDate())
})

const WEEK_NAMES = ['日', '一', '二', '三', '四', '五', '六']
const pad2 = n => String(n).padStart(2, '0')
const ymd = d => `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
const mdLabel = d => `${d.getMonth() + 1}月${d.getDate()}号`
const num = n => (n || 0).toLocaleString('en-US')

const dayOfOffset = offset => new Date(
    seasonStart.value.getFullYear(),
    seasonStart.value.getMonth(),
    seasonStart.value.getDate() + offset
)

// 第 1 天 = 开服当天；负数就是开服前
const dayNoText = dayNo => (dayNo >= 1 ? `第${dayNo}天` : `开服前第${1 - dayNo}天`)

// 数据里最晚的一天，用来决定要不要多长出一周
const latestDay = computed(() => {
    let latest = ''
    for (const item of catalog.value) {
        for (const day of item.days || []) {
            if (day.date > latest) latest = day.date
        }
    }
    return latest
})

const weekCount = computed(() => {
    if (!latestDay.value) return MIN_WEEKS
    const latest = new Date(latestDay.value + 'T00:00:00')
    const diffDays = Math.floor((latest - dayOfOffset(0)) / 86400000)
    if (diffDays < 0) return MIN_WEEKS
    return Math.max(MIN_WEEKS, Math.ceil((diffDays + 1) / WEEK_DAYS))
})

const buildWeek = (n) => {
    const days = []
    // n = 0 是开服前那一周（放王云那个老库），n >= 1 从开服第一天算
    const base = n === 0 ? -WEEK_DAYS : (n - 1) * WEEK_DAYS
    for (let i = 0; i < WEEK_DAYS; i++) {
        const d = dayOfOffset(base + i)
        days.push({
            date: ymd(d),
            label: mdLabel(d),
            weekday: '周' + WEEK_NAMES[d.getDay()],
            dayNo: base + i + 1,
        })
    }
    return {
        n,
        title: `Week ${n}`,
        days,
        from: days[0],
        to: days[WEEK_DAYS - 1],
        // 第 N 周覆盖第几天到第几天（开服当天 = 第 1 天）
        dayRange: n === 0
            ? `开服前 ${WEEK_DAYS} 天`
            : `第${days[0].dayNo}–${days[WEEK_DAYS - 1].dayNo}天`,
    }
}

const weeks = computed(() => {
    const list = []
    const week0 = buildWeek(0)
    // Week 0 只在开服前那一周确实有数据时才出现（现在放的是王云那个库）
    if (week0.days.some(day => dayEntries(day.date).length > 0)) {
        list.push(week0)
    }
    for (let w = 1; w <= weekCount.value; w++) {
        list.push(buildWeek(w))
    }
    return list
})

// 换开服日期：周分组、日序号、周报全部按新日期重算
const onSeasonStartChange = (value) => {
    if (!value) return
    seasonStartTs.value = value
    try {
        localStorage.setItem(SEASON_START_KEY, String(value))
    } catch (e) {
        // 存不了就只在本次生效
    }
    weekReportMap.value = {}
    activeWeek.value = -1
    expandedDay.value = ''
    nmessage.success(`开服第一天已设为 ${mdLabel(seasonStart.value)}`)
}

// 覆盖某一天的库（含当天条数），按条数从多到少；
// 名字本身是「11月9号」的日库即使还没数据，也算这一天的库。
const DAY_NAME_RE = /^(\d{1,2})月(\d{1,2})号$/
const dbDayOf = name => {
    const m = DAY_NAME_RE.exec(name || '')
    if (!m) return ''
    const month = Number(m[1])
    const dayOfMonth = Number(m[2])
    const d = new Date(seasonStart.value.getFullYear(), month - 1, dayOfMonth)
    if (d.getMonth() + 1 !== month || d.getDate() !== dayOfMonth) return ''
    return ymd(d)
}

const dayEntries = date => catalog.value
    .map(item => {
        const named = dbDayOf(item.name) === date
        const hit = (item.days || []).find(d => d.date === date)
        if (hit) return { name: item.name, count: hit.count, reports: item.reports, named }
        if (named) return { name: item.name, count: 0, reports: item.reports, named }
        return null
    })
    .filter(Boolean)
    // 和这一天同名的日库排前面，其次按当天条数多的排前面
    .sort((a, b) => (Number(b.named) - Number(a.named)) || (b.count - a.count))

const weekReports = (item, week) => (item.days || [])
    .filter(d => d.date >= week.from.date && d.date <= week.to.date)
    .reduce((sum, d) => sum + d.count, 0)

// 本周库：第 N 周用 weekN.db；Week 0 用王云那个老库
const weekDbOf = week => {
    const names = week.n === 0 ? ['王云王云1111'] : [`week${week.n}`]
    return catalog.value
        .filter(item => names.includes(item.name))
        .find(item => weekReports(item, week) > 0)
}

const weekSummary = week => {
    const daysCovered = week.days.filter(day => dayEntries(day.date).some(entry => entry.count > 0)).length
    const dbNames = new Set()
    let best = 0
    for (const item of catalog.value) {
        const inWeek = weekReports(item, week)
        if (inWeek > 0) {
            dbNames.add(item.name)
            if (inWeek > best) best = inWeek
        }
    }
    return { daysCovered, dbCount: dbNames.size, reports: best }
}

const currentWeek = computed(() => weeks.value.find(w => w.n === activeWeek.value) || null)

// 每一天的汇总（战报 / 翻地 / 斯巴达 / 拆要塞），来自 战报记录.db。
const daySummaries = ref({})
const dayStat = date => daySummaries.value[date] || null

const loadDaySummaries = (week) => {
    if (!week) return
    GetDaySummaries(week.from.date, week.to.date).then(v => {
        const resp = JSON.parse(v)
        if (resp.code != 200 || !Array.isArray(resp.data)) return
        const map = {}
        for (const row of resp.data) {
            if (row && row.date) map[row.date] = row
        }
        daySummaries.value = map
    }).catch(() => {})
}

const currentWeekDb = computed(() => (currentWeek.value ? weekDbOf(currentWeek.value) : null))

// 本周周报：7 天累计，固定读「战报记录.db」
const weekReportMap = ref({})
const reportLoading = ref(false)
const reportError = ref('')
const showReport = ref(false)

const currentReport = computed(() => weekReportMap.value[activeWeek.value] || null)

const loadWeekReport = (week, force = false) => {
    if (!week) return
    if (!force && weekReportMap.value[week.n]) return
    reportLoading.value = true
    reportError.value = ''
    GetWeekReport(week.from.date, week.to.date).then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200 && resp.data) {
            weekReportMap.value = { ...weekReportMap.value, [week.n]: resp.data }
        } else {
            reportError.value = resp.msg || '读取周报失败'
        }
    }).catch(e => {
        reportError.value = '读取周报失败: ' + e
    }).finally(() => {
        reportLoading.value = false
    })
}

const openReport = () => {
    if (!currentWeek.value) return
    scoreGroup.value = ''
    showReport.value = true
    loadWeekReport(currentWeek.value)
    loadWeekScores()
}

// ---- 周报表格：列和「活跃积分」页完全一致 ----
const weeklyScoreRows = ref([])
const scoreLoading = ref(false)
const scoreError = ref('')
const scoreGroup = ref('')

const fmtNumber = value => Number(value || 0).toLocaleString()
const fmtScore = value => Number(value || 0).toFixed(2)

const groupNameOf = row => (row.group_name || '').trim() || '未分组'

// 团名下拉：按名字排序，第一项是「全部团」
const scoreGroupOptions = computed(() => {
    const names = new Set()
    for (const row of weeklyScoreRows.value) {
        names.add(groupNameOf(row))
    }
    const list = Array.from(names).sort((a, b) => a.localeCompare(b, 'zh-Hans-CN'))
    return [{ label: '全部团', value: '' }, ...list.map(name => ({ label: name, value: name }))]
})

// 按团筛选后，团内按活跃积分从高到低排名（名次从 1 重新算）
// 这一周没有武勋快照的人（后端 wu_snapshot=false），表格里显示「—」
const weekWuMissingCount = computed(() => weeklyScoreRows.value.filter(row => row.wu_snapshot === false).length)

const filteredScoreRows = computed(() => {
    const rows = weeklyScoreRows.value
    if (!scoreGroup.value) return rows
    const target = scoreGroup.value
    return rows
        .filter(row => groupNameOf(row) === target)
        .slice()
        .sort((a, b) => Number(b.total_score || 0) - Number(a.total_score || 0)
            || Number(b.wu || 0) - Number(a.wu || 0)
            || String(a.member_name || '').localeCompare(String(b.member_name || ''), 'zh-Hans-CN'))
})

const scoreColumns = [
    { title: '排名', key: 'rank', width: 72, fixed: 'left', render: (_row, index) => index + 1 },
    { title: '成员', key: 'member_name', width: 150, fixed: 'left', ellipsis: { tooltip: true } },
    { title: '分组', key: 'group_name', width: 120, render: row => row.group_name || '--' },
    { title: '武勋', key: 'wu', width: 110, sorter: (a, b) => Number(a.wu || 0) - Number(b.wu || 0), render: row => (row.wu_snapshot === false ? '—' : fmtNumber(row.wu)) },
    { title: '武勋分', key: 'merit_points', width: 100, sorter: (a, b) => Number(a.merit_points || 0) - Number(b.merit_points || 0), render: row => fmtScore(row.merit_points) },
    { title: '翻地1-5', key: 'flip_low_count', width: 100, sorter: (a, b) => Number(a.flip_low_count || 0) - Number(b.flip_low_count || 0) },
    { title: '翻地1-5分', key: 'flip_low_points', width: 110, sorter: (a, b) => Number(a.flip_low_points || 0) - Number(b.flip_low_points || 0), render: row => fmtScore(row.flip_low_points) },
    { title: '翻地6-9', key: 'flip_high_count', width: 100, sorter: (a, b) => Number(a.flip_high_count || 0) - Number(b.flip_high_count || 0) },
    { title: '翻地6-9分', key: 'flip_high_points', width: 110, sorter: (a, b) => Number(a.flip_high_points || 0) - Number(b.flip_high_points || 0), render: row => fmtScore(row.flip_high_points) },
    { title: '斯巴达', key: 'spartan_count', width: 95, sorter: (a, b) => Number(a.spartan_count || 0) - Number(b.spartan_count || 0) },
    { title: '斯巴达分', key: 'spartan_points', width: 105, sorter: (a, b) => Number(a.spartan_points || 0) - Number(b.spartan_points || 0), render: row => fmtScore(row.spartan_points) },
    { title: '拆要塞', key: 'fortress_count', width: 100, sorter: (a, b) => Number(a.fortress_count || 0) - Number(b.fortress_count || 0) },
    { title: '拆要塞分', key: 'fortress_points', width: 105, sorter: (a, b) => Number(a.fortress_points || 0) - Number(b.fortress_points || 0), render: row => fmtScore(row.fortress_points) },
    { title: '活跃积分', key: 'total_score', width: 110, fixed: 'right', sorter: (a, b) => Number(a.total_score || 0) - Number(b.total_score || 0), render: row => fmtScore(row.total_score) }
]

const loadWeekScores = async () => {
    if (!currentWeek.value) return
    scoreLoading.value = true
    scoreError.value = ''
    try {
        // 周报固定用「战报记录」库：先连上它（资料库页面可能还没选库）
        const recordDb = catalog.value.find(item => item.name === '战报记录')
        if (!recordDb) {
            scoreError.value = '没找到 战报记录 库'
            return
        }
        const sel = JSON.parse(await SelectDb('战报记录'))
        if (sel.code != 200) {
            scoreError.value = sel.msg || '连接 战报记录 失败'
            return
        }
        // 后端要的是 unix 秒，且 to 不包含
        const fromTs = Math.floor(new Date(`${currentWeek.value.from.date}T00:00:00`).getTime() / 1000)
        const toTs = Math.floor(new Date(`${currentWeek.value.to.date}T00:00:00`).getTime() / 1000) + 86400
        const resp = JSON.parse(await GetWeekActiveScores(fromTs, toTs))
        if (resp.code == 200) {
            weeklyScoreRows.value = resp.data || []
            if (scoreGroup.value && !weeklyScoreRows.value.some(row => groupNameOf(row) === scoreGroup.value)) {
                scoreGroup.value = ''
            }
        } else {
            scoreError.value = resp.msg || '读取周报失败'
        }
    } catch (e) {
        scoreError.value = '读取周报失败: ' + e
    } finally {
        scoreLoading.value = false
    }
}

const exportWeeklyScore = () => {
    const source = filteredScoreRows.value
    if (!source.length) {
        nmessage.warning('没有可导出的周报数据')
        return
    }
    const weekTitle = currentWeek.value ? `本周周报_${currentWeek.value.title.replace(' ', '')}` : '本周周报'
    const title = scoreGroup.value ? `${weekTitle}_${scoreGroup.value}` : weekTitle
    const data = source.map((row, index) => ({
        排名: index + 1,
        成员: row.member_name || '',
        分组: row.group_name || '',
        武勋: row.wu_snapshot === false ? '' : Number(row.wu || 0),
        武勋分: Number(row.merit_points || 0),
        '翻地1-5次数': Number(row.flip_low_count || 0),
        '翻地1-5分': Number(row.flip_low_points || 0),
        '翻地6-9次数': Number(row.flip_high_count || 0),
        '翻地6-9分': Number(row.flip_high_points || 0),
        斯巴达次数: Number(row.spartan_count || 0),
        斯巴达分: Number(row.spartan_points || 0),
        拆要塞次数: Number(row.fortress_count || 0),
        拆要塞分: Number(row.fortress_points || 0),
        活跃积分: Number(row.total_score || 0)
    }))
    const sheet = XLSX.utils.json_to_sheet(data)
    const book = XLSX.utils.book_new()
    XLSX.utils.book_append_sheet(book, sheet, '本周周报')
    const suffix = currentWeek.value ? `_${currentWeek.value.from.date}_${currentWeek.value.to.date}` : ''
    exportWorkbook(book, `${title}${suffix}.xlsx`)
}

// 三周范围都不沾、又不是日库的库（以前赛季的库），单独列出来，不会被藏掉
const otherDbs = computed(() => {
    const firstDay = weeks.value[0].from.date
    const lastDay = weeks.value[weeks.value.length - 1].to.date
    const inAnyWeek = new Set()
    for (const item of catalog.value) {
        for (const week of weeks.value) {
            if (weekReports(item, week) > 0) {
                inAnyWeek.add(item.name)
                break
            }
        }
        const day = dbDayOf(item.name)
        if (day && day >= firstDay && day <= lastDay) {
            inAnyWeek.add(item.name)
        }
    }
    return catalog.value.filter(item => !inAnyWeek.has(item.name))
})

const spanLabel = item => {
    const days = item.days || []
    if (!days.length) return '空库'
    const first = new Date(days[0].date + 'T00:00:00')
    const last = new Date(days[days.length - 1].date + 'T00:00:00')
    return days.length === 1 ? mdLabel(first) : `${mdLabel(first)} – ${mdLabel(last)}`
}

const loadCatalog = () => {
    loading.value = true
    weekReportMap.value = {}
    GetDbCatalog().then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200 && Array.isArray(resp.data)) {
            catalog.value = resp.data
            PullRangeText().then(t => { pullRangeText.value = t || '' }).catch(() => {})
            if (activeWeek.value >= 0) {
                const week = weeks.value.find(w => w.n === activeWeek.value)
                loadWeekReport(week, true)
                loadDaySummaries(week)
            }
        } else {
            nmessage.error(resp.msg || '读取资料库失败')
            loadFallbackList()
        }
    }).catch(e => {
        nmessage.error('读取资料库失败: ' + e)
        loadFallbackList()
    }).finally(() => {
        loading.value = false
    })
}

// 老版本后端没有 GetDbCatalog 时，退化成只有库名（没有条数）
const loadFallbackList = () => {
    GetDbList().then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200) {
            catalog.value = (resp.data || []).map(name => ({ name, reports: 0, days: [] }))
        }
    }).catch(() => {})
}

const handleSelect = (name) => {
    if (selecting.value) return
    selecting.value = true
    selectedName.value = name
    SelectDb(name).then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200) {
            sessionStorage.setItem('selectedDb', name)
            router.push('/')
        } else {
            nmessage.error(resp.msg)
        }
    }).catch(e => {
        nmessage.error('连接数据库失败: ' + e)
    }).finally(() => {
        selecting.value = false
        selectedName.value = ''
    })
}

const openWeek = (n) => {
    activeWeek.value = n
    expandedDay.value = ''
    const week = weeks.value.find(w => w.n === n)
    loadWeekReport(week)
    loadDaySummaries(week)
}

const backToWeeks = () => {
    activeWeek.value = -1
    expandedDay.value = ''
}

const promptCreateForDay = (day) => {
    newDbName.value = day.label
    showCreateModal.value = true
}

// ---- 删除某一天 ----
const deletingDay = ref('')

const confirmDeleteDay = (day) => {
    const entries = dayEntries(day.date)
    const total = entries.reduce((sum, entry) => sum + (entry.count || 0), 0)
    dialog.warning({
        title: `删除 ${day.label} 的数据？`,
        content: `会把 ${day.date} 的战报从所有库里删掉（战报记录、这天的日库、周库都会删），删之前每个库自动备份成 .bak-时间。`
            + ` 这次涉及 ${entries.length} 个库、合计 ${total} 条记录（同一天的数据在不同库里各有一份）。`,
        positiveText: '删除',
        negativeText: '取消',
        onPositiveClick: () => deleteDay(day),
    })
}

const deleteDay = (day) => {
    deletingDay.value = day.date
    return DeleteDayData(day.date).then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200) {
            nmessage.success(resp.msg || '已删除')
            loadCatalog()
        } else {
            nmessage.error(resp.msg || '删除失败')
        }
    }).catch(e => {
        nmessage.error('删除失败: ' + e)
    }).finally(() => {
        deletingDay.value = ''
    })
}

// ---- 合并成一个总库 ----
const merging = ref(false)

const confirmMerge = () => {
    dialog.warning({
        title: '把所有库合并到「战报记录.db」？',
        content: `会把当前 ${catalog.value.length} 个库按 battle_id 去重合并成一个总库（重复的只留一条）。`
            + ' 每个源库合并前都会先备份到 backups/，合并成功后删除源库文件。'
            + ' 之后抓取只写总库，按天查看、周报都不受影响。',
        positiveText: '开始合并',
        negativeText: '取消',
        onPositiveClick: () => mergeDbs(),
    })
}

const mergeDbs = () => {
    merging.value = true
    return MergeAllDbsToMaster().then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200) {
            nmessage.success(resp.msg || '合并完成')
            if (resp.data && resp.data.master) sessionStorage.setItem('selectedDb', String(resp.data.master).replace(/\.db$/, ''))
            loadCatalog()
        } else {
            nmessage.error(resp.msg || '合并失败')
        }
    }).catch(e => {
        nmessage.error('合并失败: ' + e)
    }).finally(() => {
        merging.value = false
    })
}

const handleCreate = () => {
    if (!newDbName.value.trim()) {
        nmessage.warning('请输入数据库名称')
        return
    }
    creating.value = true
    CreateDb(newDbName.value.trim()).then(v => {
        const resp = JSON.parse(v)
        if (resp.code == 200) {
            nmessage.success(resp.msg)
            sessionStorage.setItem('selectedDb', newDbName.value.trim())
            router.push('/')
        } else {
            nmessage.error(resp.msg)
        }
    }).catch(e => {
        nmessage.error('创建数据库失败: ' + e)
    }).finally(() => {
        creating.value = false
    })
}

onMounted(() => {
  loadReportSync()
  loadCatalog()
  loadAutoSync()
  loadDailyPull()
  refreshPullProgress()
  pullProgressTimer = setInterval(refreshPullProgress, 5000)
  PullCutoff().then(t => { pullCutoffTs.value = Number(t) || 0 }).catch(() => {})
})
onUnmounted(() => {
  if (pullProgressTimer) clearInterval(pullProgressTimer)
})
</script>

<template>
    <n-modal v-model:show="showCreateModal" preset="card" title="创建数据库" size="small"
        style="width: 400px" :bordered="false" :mask-closable="false" to="body">
        <n-input v-model:value="newDbName" placeholder="请输入数据库名称" @keyup.enter="handleCreate" />
        <template #footer>
            <div style="display: flex; justify-content: flex-end; gap: 8px;">
                <n-button strong secondary type="primary" :loading="creating" @click="handleCreate">
                    创建并进入
                </n-button>
                <n-button strong secondary @click="showCreateModal = false">
                    取消
                </n-button>
            </div>
        </template>
    </n-modal>

    <!-- 拉取战报 -->
    <n-modal v-model:show="showPullModal" preset="card" title="拉取战报" style="width: 480px">
        <div style="display: flex; flex-direction: column; gap: 14px;">
            <div style="color: #9aa0a6; font-size: 13px;">
                先把游戏停在「同盟战报」页，再点开始。程序会从「开始日期」往前翻到「结束日期」当天 00:00 为止，按天入库。
            </div>
            <div style="display: flex; align-items: center; gap: 10px;">
                <span style="font-size: 14px;">开始日期</span>
                <n-date-picker v-model:value="pullStartDay" type="date" :clearable="false" style="width: 200px" />
            </div>
            <div style="display: flex; align-items: center; gap: 10px;">
                <span style="font-size: 14px;">结束日期</span>
                <n-date-picker v-model:value="pullEndDay" type="date" :clearable="false" style="width: 200px" />
            </div>
            <div style="font-size: 13px; color: #c8ccd0;">
                本次截止：<b>{{ fmtTs(pullCutoffTs) }}</b>
                <span v-if="pullRangeText" style="margin-left: 10px; color: #8c9096;">上次范围：{{ pullRangeText }}</span>
            </div>
            <div style="display: flex; justify-content: flex-end; gap: 8px;">
                <n-button @click="showPullModal = false">关闭</n-button>
                <n-button type="primary" :loading="pullBusy" @click="startPull">开始拉取</n-button>
            </div>
        </div>
    </n-modal>

    <!-- 按日期拆分日库 -->
    <n-modal v-model:show="showSplitModal" preset="card" title="按日期拆分日库" style="width: 480px">
        <div style="display: flex; flex-direction: column; gap: 14px;">
            <div style="color: #9aa0a6; font-size: 13px;">
                把「战报记录.db」按自然日拆成「11月X号.db」。用的是本机时区的 00:00–24:00，
                和程序里 date(time,'unixepoch','localtime') 的口径一致，11月15号和16号不会混。
                已经存在且里面有数据的日库会跳过。
            </div>
            <div style="display: flex; align-items: center; gap: 10px;">
                <span style="font-size: 14px;">开始日期</span>
                <n-date-picker v-model:value="splitStart" type="date" :clearable="false" style="width: 200px" />
            </div>
            <div style="display: flex; align-items: center; gap: 10px;">
                <span style="font-size: 14px;">结束日期</span>
                <n-date-picker v-model:value="splitEnd" type="date" :clearable="false" style="width: 200px" />
            </div>
            <div v-if="splitResult" style="font-size: 12px; color: #b8bcc2; white-space: pre-wrap; max-height: 160px; overflow: auto;">
                {{ splitResult }}
            </div>
            <div style="display: flex; justify-content: flex-end; gap: 8px;">
                <n-button @click="showSplitModal = false">关闭</n-button>
                <n-button type="primary" :loading="splitBusy" @click="runSplit">开始拆分</n-button>
            </div>
        </div>
    </n-modal>

    <!-- 本周周报：格式与「活跃积分」一致，7 天累计 -->
    <n-modal v-model:show="showReport" preset="card" size="huge" :bordered="false"
        style="width: 1280px; max-width: 96vw" to="body">
        <template #header>
            <div class="report-modal-title">
                本周周报 · {{ currentWeek ? currentWeek.title : '' }}
                <span class="report-modal-range" v-if="currentWeek">
                    {{ currentWeek.from.date }} – {{ currentWeek.to.date }} · 7 天累计 · 数据来自 战报记录
                </span>
            </div>
        </template>

        <div class="report-toolbar">
            <div class="report-toolbar-left">
                <n-select v-model:value="scoreGroup" :options="scoreGroupOptions" size="small"
                    placeholder="按团筛选" style="width: 180px" />
                <span class="section-hint" v-if="scoreGroup">
                    {{ scoreGroup }} · 团内共 {{ filteredScoreRows.length }} 人 · 按活跃积分排名
                </span>
                <span class="section-hint" v-else>全部团 · 共 {{ weeklyScoreRows.length }} 人</span>
                <span class="section-hint" style="color: #e8a33d" v-if="weekWuMissingCount">
                    本周有 {{ weekWuMissingCount }} 人没有武勋快照（显示为 —）
                </span>
            </div>
            <div class="report-toolbar-right">
                <n-button size="small" :loading="scoreLoading" @click="loadWeekScores">
                    刷新
                </n-button>
                <n-button size="small" type="primary" :disabled="!filteredScoreRows.length" @click="exportWeeklyScore">
                    导出 Excel
                </n-button>
            </div>
        </div>

        <n-data-table
            v-if="filteredScoreRows.length"
            :columns="scoreColumns"
            :data="filteredScoreRows"
            :loading="scoreLoading"
            :pagination="{ pageSize: 50 }"
            :scroll-x="1680"
            size="small"
        />
        <div class="db-list-loading" v-else-if="scoreLoading">
            <n-spin size="medium" />
            <span>正在汇总这一周的活跃积分...</span>
        </div>
        <n-empty v-else :description="scoreError || '这一周还没有活跃积分数据'" style="padding: 40px 0;" />
    </n-modal>

    <div class="library-page">
        <div class="library-container">
            <!-- 第一层：每周 -->
            <template v-if="activeWeek < 0">
                <div class="library-header">
                    <div class="library-icon">
                        <Layers :size="26" />
                    </div>
                    <h1 class="library-title">资料库</h1>
                    <p class="library-desc">
                        按周查看已搜集的战报库 · 共 {{ catalog.length }} 个库
                    </p>
                </div>

                <div class="library-actions">
                    <n-button size="small" @click="loadCatalog" :loading="loading">
                        <template #icon><RefreshCw :size="14" /></template>
                        重新扫描
                    </n-button>
                    <n-button size="small" type="primary" @click="showCreateModal = true">
                        <template #icon><Plus :size="14" /></template>
                        创建数据库
                    </n-button>
                    <n-button size="small" type="warning" secondary :loading="merging"
                        :disabled="catalog.length < 2" @click="confirmMerge">
                        <template #icon><GitMerge :size="14" /></template>
                        合并为一个总库
                    </n-button>
                    <n-button size="small" secondary @click="router.push('/battle-record')">
                        <template #icon><BarChart3 :size="14" /></template>
                        数据查询
                    </n-button>
                </div>

                <div class="season-row">
                    <span class="season-label">开服第一天</span>
                    <n-date-picker :value="seasonStartTs" type="date" size="small" :clearable="false"
                        style="width: 150px" @update:value="onSeasonStartChange" />
                    <span class="season-hint">
                        {{ mdLabel(seasonStart) }} = 第 1 天，每 7 天一周（第 8 天就是 Week 2 的第一天）
                    </span>
                </div>

                <div class="db-list-loading" v-if="loading">
                    <n-spin size="medium" />
                    <span>正在扫描资料库...</span>
                </div>

                <div class="week-list" v-else-if="catalog.length > 0">
                    <div class="week-card" v-for="week in weeks" :key="week.n"
                        :class="{ 'week-card--empty': weekSummary(week).daysCovered === 0 }"
                        @click="openWeek(week.n)">
                        <div class="week-card-main">
                            <div class="week-badge">
                                <CalendarDays :size="18" />
                            </div>
                            <div class="week-text">
                                <div class="week-title">{{ week.title }}</div>
                                <div class="week-range">
                                    {{ week.from.label }} – {{ week.to.label }} · {{ week.dayRange }}
                                </div>
                            </div>
                        </div>
                        <div class="week-meta">
                            <template v-if="weekSummary(week).daysCovered > 0">
                                <span class="tag tag--ok">{{ weekSummary(week).daysCovered }} 天有数据</span>
                                <span class="tag">{{ weekSummary(week).dbCount }} 个库</span>
                                <span class="tag tag--num">{{ num(weekSummary(week).reports) }} 条</span>
                            </template>
                            <span class="tag tag--off" v-else>还没有数据</span>
                            <ChevronRight :size="16" class="week-arrow" />
                        </div>
                    </div>

                    <div class="other-block" v-if="otherDbs.length">
                        <div class="other-title">其他库（不在 {{ weeks[0].from.label }} – {{ weeks[weeks.length - 1].to.label }} 之间）</div>
                        <div class="db-item" v-for="db in otherDbs" :key="db.name"
                            @click="handleSelect(db.name)">
                            <div class="db-item-left">
                                <div class="db-item-icon"><Database :size="16" /></div>
                                <div>
                                    <span class="db-item-name">{{ db.name }}</span>
                                    <div class="db-item-sub">{{ spanLabel(db) }} · {{ num(db.reports) }} 条</div>
                                </div>
                            </div>
                            <div class="db-item-right">
                                <n-spin :size="14" v-if="selecting && selectedName === db.name" />
                                <ChevronRight :size="16" v-else />
                            </div>
                        </div>
                    </div>
                </div>

                <n-empty v-else description="未找到数据库文件" style="padding: 32px 0;" />
            </template>

            <!-- 第二层：这一周里的每一天 -->
            <template v-else-if="currentWeek">
                <div class="week-head">
                    <n-button quaternary size="small" @click="backToWeeks">
                        <template #icon><ChevronLeft :size="16" /></template>
                        返回
                    </n-button>
                    <div class="week-head-text">
                        <h1 class="week-head-title">{{ currentWeek.title }}</h1>
                        <p class="week-head-range">
                            {{ currentWeek.from.label }} – {{ currentWeek.to.label }}
                            · {{ currentWeek.dayRange }}
                            · {{ weekSummary(currentWeek).daysCovered }} 天有数据
                        </p>
                    </div>
                    <n-button quaternary size="small" @click="loadCatalog" :loading="loading">
                        <template #icon><RefreshCw :size="14" /></template>
                    </n-button>
                </div>

                <div class="db-list-loading" v-if="loading">
                    <n-spin size="medium" />
                    <span>正在扫描资料库...</span>
                </div>

                <template v-else>
                    <div class="report-card">
                        <div class="report-card-top">
                            <div class="report-card-head">
                                <div class="report-icon"><BarChart3 :size="18" /></div>
                                <div class="report-text">
                                    <div class="report-title">本周周报</div>
                                    <div class="report-sub">
                                        {{ currentWeek.from.label }} – {{ currentWeek.to.label }} ·
                                        {{ currentWeek.dayRange }} · 7 天累计 ·
                                        数据来自 {{ currentReport ? currentReport.db : '战报记录' }}
                                    </div>
                                </div>
                            </div>
                            <n-button size="small" type="primary" @click="openReport">查看周报</n-button>
                        </div>
                        <div class="report-nums">
                            <template v-if="currentReport">
                                <span class="report-num"><b>{{ num(currentReport.reports) }}</b> 战报</span>
                                <span class="report-num"><b>{{ num(currentReport.pvp) }}</b> 玩家对战</span>
                                <span class="report-num"><b>{{ num(currentReport.player_count) }}</b> 参战玩家</span>
                                <span class="report-num"><b>{{ num(currentReport.union_count) }}</b> 同盟</span>
                            </template>
                            <span class="report-num" v-else>{{ reportLoading ? '统计中…' : (reportError || '暂无数据') }}</span>
                        </div>
                    </div>

                    <div class="pull-row">
                        <div class="weekdb-left">
                            <div class="db-item-icon"><RefreshCw :size="16" /></div>
                            <div>
                                <span class="db-item-name">战报拉取</span>
                                <div class="db-item-sub">
                                    拉取战报、每天自动拉取、按日期拆分日库、战报库对账、自动上传服务器 —— 全部在这一页
                                </div>
                                <div v-if="pullProgressText" class="pull-progress">{{ pullProgressText }}</div>
                            </div>
                        </div>
                        <div style="display: flex; gap: 8px;">
                            <n-button size="small" type="primary" @click="router.push('/pull-report')">打开战报拉取</n-button>
                            <n-button size="small" secondary :loading="pullBusy" @click="stopPull">停止</n-button>
                        </div>
                    </div>

                    <div class="weekdb-row" v-if="currentWeekDb">
                        <div class="weekdb-left">
                            <div class="db-item-icon"><Database :size="16" /></div>
                            <div>
                                <span class="db-item-name">本周库 · {{ currentWeekDb.name }}</span>
                                <div class="db-item-sub">
                                    {{ currentWeek.from.label }} – {{ currentWeek.to.label }} ·
                                    {{ num(weekReports(currentWeekDb, currentWeek)) }} 条
                                </div>
                            </div>
                        </div>
                        <span class="weekdb-only">只读</span>
                    </div>

                    <div class="day-list">
                        <div class="day-row" v-for="day in currentWeek.days" :key="day.date">
                            <div class="day-head">
                                <div class="day-name">
                                    {{ day.label }}
                                    <span class="day-weekday">{{ day.weekday }}</span>
                                    <span class="day-no">{{ dayNoText(day.dayNo) }}</span>
                                </div>
                                <span class="tag tag--off" v-if="!(dayStat(day.date) && dayStat(day.date).reports > 0)">无数据</span>
                            </div>

                            <div class="day-stats" v-if="dayStat(day.date) && dayStat(day.date).reports > 0">
                                <span>战报 {{ num(dayStat(day.date).reports) }}</span>
                                <span>翻地 {{ num(dayStat(day.date).land_flips) }}</span>
                                <span>斯巴达 {{ num(dayStat(day.date).spartan) }}</span>
                                <span>拆要塞 {{ num(dayStat(day.date).fortress) }}</span>
                            </div>
                        </div>
                    </div>
                </template>
            </template>
        </div>
    </div>
</template>

<style scoped lang="scss">
.library-page {
    display: flex;
    align-items: flex-start;
    justify-content: center;
    min-height: 100%;
    padding: 56px 24px 64px;
    background: var(--color-bg);
}

.library-container {
    width: 100%;
    max-width: 720px;
}

.library-header {
    text-align: center;
    margin-bottom: 22px;
}

.library-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 56px;
    height: 56px;
    border-radius: 14px;
    background: linear-gradient(135deg, #404040, #171717);
    color: #fff;
    margin-bottom: 16px;
}

.library-title {
    font-size: 22px;
    font-weight: 700;
    color: var(--color-text);
    margin: 0 0 6px;
}

.library-desc {
    font-size: 13px;
    color: var(--color-text-secondary);
    margin: 0;
}

.library-actions {
    display: flex;
    justify-content: center;
    gap: 12px;
    margin-bottom: 16px;
}

/* ---- 开服第一天 ---- */
.season-row {
    display: flex;
    align-items: center;
    justify-content: center;
    flex-wrap: wrap;
    gap: 10px;
    margin: -6px 0 18px;
    font-size: 12px;
    color: var(--color-text-secondary);
}

.season-label {
    font-weight: 500;
    color: var(--color-text);
}

.season-hint {
    opacity: 0.85;
}

.db-list-loading {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 40px 0;
    color: var(--color-text-secondary);
    font-size: 14px;
}

.week-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
}

.week-card {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 16px 18px;
    border-radius: 12px;
    border: 1px solid var(--color-border);
    background: var(--color-surface);
    cursor: pointer;
    user-select: none;
    transition: border-color 0.15s, transform 0.15s, background-color 0.15s;

    &:hover {
        border-color: var(--color-accent);
        background: var(--color-surface-hover);
    }

    &:active {
        transform: scale(0.995);
    }

    &--empty {
        opacity: 0.72;
    }
}

.week-card-main {
    display: flex;
    align-items: center;
    gap: 12px;
}

.week-badge {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 38px;
    height: 38px;
    border-radius: 10px;
    background: var(--color-primary-light);
    color: var(--color-accent);
}

.week-title {
    font-size: 15px;
    font-weight: 600;
    color: var(--color-text);
}

.week-range {
    font-size: 12px;
    color: var(--color-text-secondary);
    margin-top: 2px;
}

.week-meta {
    display: flex;
    align-items: center;
    gap: 8px;
}

.week-arrow {
    color: var(--color-text-secondary);
}

.tag {
    padding: 2px 8px;
    border-radius: 999px;
    font-size: 11px;
    color: var(--color-text-secondary);
    background: var(--color-primary-light);
    white-space: nowrap;
}

.tag--ok {
    color: var(--color-success);
}

.tag--num {
    color: var(--color-accent);
}

.tag--off {
    color: var(--color-text-secondary);
    opacity: 0.8;
}

.other-block {
    margin-top: 18px;
    padding-top: 14px;
    border-top: 1px dashed var(--color-border);
    display: flex;
    flex-direction: column;
    gap: 6px;
}

.other-title {
    font-size: 12px;
    color: var(--color-text-secondary);
    margin-bottom: 4px;
}

.db-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid var(--color-border);
    background: var(--color-surface);
    cursor: pointer;
    user-select: none;
    transition: border-color 0.15s, background-color 0.15s;

    &:hover {
        border-color: var(--color-accent);
        background: var(--color-surface-hover);
    }
}

.db-item-left {
    display: flex;
    align-items: center;
    gap: 10px;
}

.db-item-icon {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    border-radius: 8px;
    background: var(--color-primary-light);
    color: var(--color-accent);
    flex-shrink: 0;
}

.db-item-name {
    font-size: 13px;
    font-weight: 500;
    color: var(--color-text);
}

.db-item-sub {
    font-size: 11px;
    color: var(--color-text-secondary);
    margin-top: 2px;
}

.db-item-right {
    display: flex;
    align-items: center;
    color: var(--color-text-secondary);
}

.week-head {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 16px;
}

.week-head-text {
    flex: 1;
    min-width: 0;
}

.week-head-title {
    font-size: 18px;
    font-weight: 700;
    color: var(--color-text);
    margin: 0;
}

.week-head-range {
    font-size: 12px;
    color: var(--color-text-secondary);
    margin: 2px 0 0;
}

.pull-progress {
  margin-top: 2px;
  font-size: 12px;
  color: #2f7a5a;
}

.pull-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 16px;
    margin-bottom: 12px;
    border-radius: 12px;
    border: 1px dashed var(--color-accent);
    background: var(--color-primary-light);
}

.weekdb-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 16px;
    margin-bottom: 12px;
    border-radius: 12px;
    border: 1px solid var(--color-accent);
    background: var(--color-primary-light);
}

.weekdb-left {
    display: flex;
    align-items: center;
    gap: 10px;
}

.day-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
}

.day-row {
    padding: 12px 14px;
    border-radius: 12px;
    border: 1px solid var(--color-border);
    background: var(--color-surface);
}

.day-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
}

.day-name {
    font-size: 14px;
    font-weight: 600;
    color: var(--color-text);
}

.day-weekday {
    margin-left: 6px;
    font-size: 11px;
    font-weight: 400;
    color: var(--color-text-secondary);
}

.day-no {
    margin-left: 6px;
    padding: 1px 7px;
    border-radius: 999px;
    font-size: 10px;
    font-weight: 500;
    color: var(--color-accent);
    background: var(--color-primary-light);
    vertical-align: 1px;
}

.day-actions {
    display: flex;
    align-items: center;
    gap: 8px;
}

.day-toggle {
    border: none;
    background: none;
    padding: 0;
    font-size: 11px;
    color: var(--color-text-secondary);
    cursor: pointer;

    &:hover {
        color: var(--color-accent);
    }
}

.day-delete {
    border: none;
    background: none;
    padding: 0;
    font-size: 11px;
    color: var(--color-text-secondary);
    opacity: 0.75;
    cursor: pointer;

    &:hover:not(:disabled) {
        color: var(--color-error);
        opacity: 1;
    }

    &:disabled {
        cursor: default;
        opacity: 0.5;
    }
}

.day-stats {
    display: flex;
    flex-wrap: wrap;
    gap: 14px;
    margin-top: 8px;
    font-size: 12px;
    color: var(--color-text-secondary);
}

.weekdb-only {
    font-size: 12px;
    color: var(--color-text-secondary);
    border: 1px solid var(--color-border);
    border-radius: 6px;
    padding: 2px 8px;
}

.view-entry {
    margin-top: 10px;
    cursor: default;
    align-items: center;
}

.view-entry:hover {
    border-color: var(--color-border);
    background-color: var(--color-surface);
}

.view-entry .db-item-main {
    display: flex;
    align-items: flex-start;
    gap: 10px;
}

.view-entry-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    justify-content: flex-end;
}

.day-dbs {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    margin-top: 10px;
}

.db-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-radius: 8px;
    border: 1px solid var(--color-border);
    background: transparent;
    color: var(--color-text-secondary);
    font-size: 12px;
    cursor: pointer;
    transition: border-color 0.15s, color 0.15s, background-color 0.15s;

    &:hover:not(:disabled) {
        border-color: var(--color-accent);
        color: var(--color-text);
        background: var(--color-surface-hover);
    }

    &:disabled {
        opacity: 0.6;
        cursor: default;
    }

    &--primary {
        border-color: var(--color-accent);
        color: var(--color-text);
        background: var(--color-primary-light);
    }
}

.db-chip-name {
    font-weight: 500;
}

.db-chip-count {
    font-size: 11px;
    opacity: 0.8;
}

.day-total {
    font-size: 11px;
    color: var(--color-text-secondary);
    opacity: 0.8;
}

/* ---- 本周周报 ---- */
.report-card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 14px 16px;
    margin-bottom: 10px;
    border-radius: 12px;
    border: 1px solid var(--color-accent);
    background: var(--color-primary-light);
}

.report-card-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
}

.report-card-head {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
}

.report-icon {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    border-radius: 8px;
    background: var(--color-surface);
    color: var(--color-accent);
}

.report-title {
    font-size: 14px;
    font-weight: 700;
    color: var(--color-text);
}

.report-sub {
    font-size: 11px;
    color: var(--color-text-secondary);
    margin-top: 2px;
}

.report-nums {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 14px;
    padding-left: 42px;
    font-size: 12px;
    color: var(--color-text-secondary);
}

.report-num b {
    font-size: 15px;
    color: var(--color-text);
    margin-right: 2px;
}

.report-modal-title {
    font-size: 16px;
    font-weight: 700;
    color: var(--color-text);
}

.report-modal-range {
    margin-left: 10px;
    font-size: 12px;
    font-weight: 400;
    color: var(--color-text-secondary);
}

.report-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 10px;
    margin-bottom: 12px;
}

.report-toolbar-left,
.report-toolbar-right {
    display: flex;
    align-items: center;
    gap: 10px;
}
</style>