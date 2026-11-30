<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { NCard, NButton, NSpace, NTag, NInput, NEmpty, NGrid, NGi, NAlert, NSwitch, useMessage } from 'naive-ui'
import { GetActiveReadonlyQueryResult, GetTeamUser, RunActiveReadonlyQuery, StartMumuCaptureGateway, GetMumuCaptureGatewayStatus, StopMumuCaptureGateway, GetMemberAutoRefresh, SetMemberAutoRefresh } from '../../wailsjs/go/main/App'
import { formatTimestamp, splitwid } from '@/utils/format'
import { parseResponse } from '@/utils/response'
import * as XLSX from 'xlsx'
import { exportWorkbook } from '@/utils/exportExcel'
import { Search, RefreshCw, Download, UserPlus } from 'lucide-vue-next'

const nmessage = useMessage()
const teamUsers = ref([])
const usersNum = ref(0)
const searchText = ref('')
const loading = ref(false)
const syncLoading = ref(false)
const gatewayLoading = ref(false)
const gateway = ref(null)

const regionNames = {
    1: '司隶',
    2: '雍州',
    3: '兖州',
    4: '豫州',
    5: '冀州',
    6: '青州',
    7: '徐州',
    8: '扬州',
    9: '并州',
    10: '凉州',
    11: '益州',
    12: '幽州',
    13: '荆州',
}

const regionLabel = (region) => {
    const value = Number(region || 0)
    if (!value) return '--'
    return regionNames[value] ? `${regionNames[value]} (${value})` : `未知 (${value})`
}

const filteredUsers = computed(() => {
    if (!searchText.value) return teamUsers.value
    const keyword = searchText.value.toLowerCase()
    return teamUsers.value.filter(u =>
        u.name.toLowerCase().includes(keyword) ||
        u.group.toLowerCase().includes(keyword) ||
        String(u.official_name || '').toLowerCase().includes(keyword) ||
        String(u.region || '').includes(keyword) ||
        regionLabel(u.region).toLowerCase().includes(keyword)
    )
})

const statFields = [
    { label: 'ID', value: u => u.id },
    { label: '分组', value: u => u.group },
    { label: '职位', value: u => u.official_name || '--' },
    { label: '州府', value: u => regionLabel(u.region) },
    { label: '势力', value: u => u.power },
    { label: '周武勋', value: u => u.wu, highlight: true },
    { label: '攻城字段合计', value: u => Number(u.demolition_value || 0).toLocaleString(), highlight: true },
    { label: '守军战报数', value: u => Number(u.garrison_reports || 0).toLocaleString() },
    { label: '总贡献', value: u => u.contribute_total },
    { label: '周贡献', value: u => u.contribute_week },
    { label: '位置', value: u => splitwid(u.pos) },
    { label: '进盟时间', value: u => formatTimestamp(u.join_time), span: 2 },
]

const memberAuto = ref({ enabled: false, interval_minutes: 60, last_at_text: '', last_error: '' })
// MuMu 采集网关已从界面移除，它的「网关没在跑」提示不再显示；其它真错误照常展示。
const memberAutoError = computed(() => {
  const e = memberAuto.value.last_error || ''
  return /MuMu 模式|采集网关没在跑/.test(e) ? '' : e
})

const loadMemberAuto = async () => {
    try {
        memberAuto.value = parseResponse(await GetMemberAutoRefresh()) || memberAuto.value
    } catch (error) {
        // 状态读不到不影响主流程
    }
}

const toggleMemberAuto = async (value) => {
    try {
        parseResponse(await SetMemberAutoRefresh(!!value, Number(memberAuto.value.interval_minutes) || 60))
        memberAuto.value.enabled = !!value
        nmessage.success(value ? '已开启自动刷新成员（含武勋）' : '已关闭自动刷新成员')
    } catch (error) {
        nmessage.error('设置失败：' + (error.message || error))
    } finally {
        await loadMemberAuto()
    }
}

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))

const syncuser = async () => {
    syncLoading.value = true
    try {
        parseResponse(await RunActiveReadonlyQuery('alliance-members', 0))
        for (let attempt = 0; attempt < 20; attempt++) {
            await sleep(500)
            const result = parseResponse(await GetActiveReadonlyQueryResult()) || {}
            if (result.available && Number(result.result?.cmd) === 103) {
                await getUserList()
                nmessage.success(result.result?.summary || '同盟成员已主动刷新')
                return
            }
        }
        await getUserList()
        nmessage.warning('请求已发出，成员回包仍在等待；稍后点击刷新查看')
    } catch (error) {
        nmessage.error('主动同步成员失败：' + (error.message || error))
    } finally {
        syncLoading.value = false
    }
}

const startMumuGateway = async () => {
    gatewayLoading.value = true
    try {
        gateway.value = parseResponse(await StartMumuCaptureGateway())
        nmessage.success('MuMu 采集网关已启动；请按下方参数配置 Android Agent')
    } catch (error) {
        nmessage.error('启动 MuMu 采集网关失败：' + (error.message || error))
    } finally {
        gatewayLoading.value = false
    }
}

const stopMumuGateway = async () => {
    try {
        parseResponse(await StopMumuCaptureGateway())
        gateway.value = null
        nmessage.success('MuMu 采集网关已停止')
    } catch (error) {
        nmessage.error('停止 MuMu 采集网关失败：' + (error.message || error))
    }
}

let gatewayTimer = null
const refreshGatewayStatus = async () => {
    if (!gateway.value) return
    try {
        const status = parseResponse(await GetMumuCaptureGatewayStatus()) || {}
        gateway.value = { ...gateway.value, ...status }
        if (!status.running) gateway.value = null
    } catch { /* Keep the last visible connection details if status polling fails. */ }
}

async function getUserList() {
    loading.value = true
    teamUsers.value = []
    usersNum.value = 0
    try {
        const data = parseResponse(await GetTeamUser()) || []
        teamUsers.value = data
        usersNum.value = data.length
    } catch (error) {
        nmessage.error('读取同盟成员失败：' + (error.message || error))
    } finally {
        loading.value = false
    }
}

const exportExcel = () => {
    const data = [['名字', '分组', '职位', '职位槽位', '州府', '势力', '本周武勋', '攻城字段合计', '守军战报数', '总贡献', '周贡献', '位置', '进盟时间']]
    teamUsers.value.forEach(v => {
        data.push([
            v.name, v.group, v.official_name || '', v.official_id ? Number(v.official_slot || 0) + 1 : '', regionLabel(v.region), v.power, v.wu,
            Number(v.demolition_value || 0), Number(v.garrison_reports || 0),
            v.contribute_total, v.contribute_week,
            splitwid(v.pos), formatTimestamp(v.join_time),
        ])
    })
    const ws = XLSX.utils.aoa_to_sheet(data)
    const wb = XLSX.utils.book_new()
    XLSX.utils.book_append_sheet(wb, ws, 'Sheet1')
    exportWorkbook(wb, `${formatTimestamp(parseInt(new Date().getTime() / 1000))}同盟成员表.xlsx`)
}

onMounted(() => {
    getUserList()
    loadMemberAuto()
    gatewayTimer = setInterval(refreshGatewayStatus, 2000)
})

onUnmounted(() => {
    if (gatewayTimer) clearInterval(gatewayTimer)
})
</script>

<template>
    <div class="page-teamuser">
        <n-card class="page-card" embedded>
            <div class="page-header">
                <div class="page-header-info">
                    <h2 class="page-title">同盟成员</h2>
                    <p class="page-desc">成员数量：{{ usersNum }}</p>
                    <p class="auto-refresh-line">
                        自动刷新成员/武勋
                        <n-switch size="small" :value="memberAuto.enabled" @update:value="toggleMemberAuto" />
                        <span class="auto-refresh-meta">
                            每 {{ memberAuto.interval_minutes || 60 }} 分钟
                            <template v-if="memberAuto.last_at_text"> · 上次 {{ memberAuto.last_at_text }}</template>
                            <template v-else> · 还没跑过</template>
                            <span v-if="memberAutoError" class="auto-refresh-error"> · {{ memberAutoError }}</span>
                        </span>
                    </p>
                </div>
                <n-space>
                    <n-button @click="getUserList" :loading="loading">
                        <template #icon><RefreshCw :size="16" /></template>
                        刷新
                    </n-button>
                    <n-button type="primary" secondary @click="syncuser" :loading="syncLoading">
                        <template #icon><UserPlus :size="16" /></template>
                        主动同步（PC / 模拟器）
                    </n-button>
                    <n-button type="primary" @click="exportExcel">
                        <template #icon><Download :size="16" /></template>
                        导出表格
                    </n-button>
                </n-space>
            </div>

            <n-input
                v-model:value="searchText"
                placeholder="搜索成员名字、分组、职位或州府..."
                clearable
                class="search-input"
            >
                <template #prefix>
                    <Search :size="16" />
                </template>
            </n-input>
            <p class="battle-stat-note">攻城字段合计按已保存战报的 attacker_xwc 求和，需用实际战报确认该字段是否等同拆迁值。守军战报数按 garrison 标记计条数，不等于击杀士兵数；当前数据没有精确守军击杀量。</p>

            <div class="member-list" v-if="filteredUsers.length > 0">
                <div class="member-card" v-for="user in filteredUsers" :key="user.id">
                    <div class="member-header">
                        <span class="member-name">{{ user.name }}</span>
                        <n-tag :bordered="false" type="info" size="small">{{ user.group }}</n-tag>
                        <n-tag v-if="user.official_name" :bordered="false" type="warning" size="small">{{ user.official_name }}</n-tag>
                        <n-tag :bordered="false" type="success" size="small">{{ regionLabel(user.region) }}</n-tag>
                    </div>
                    <n-grid :cols="2" :x-gap="12" :y-gap="8" class="member-stats">
                        <n-gi v-for="field in statFields" :key="field.label" :span="field.span || 1">
                            <div class="stat-item">
                                <span class="stat-label">{{ field.label }}</span>
                                <span class="stat-value" :class="{ highlight: field.highlight }">{{ field.value(user) }}</span>
                            </div>
                        </n-gi>
                    </n-grid>
                </div>
            </div>
            <n-empty v-else description="暂无成员数据" style="padding: 60px 0;" />
        </n-card>
    </div>
</template>

<style scoped lang="scss">
.page-teamuser {
    display: flex;
    flex-direction: column;
}
.mumu-capture-card { margin-bottom: 16px; }
.mumu-capture-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.mumu-capture-desc { margin-top: 4px; color: var(--color-text-secondary); }
.mumu-capture-details { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 20px; margin-top: 12px; }
.mumu-capture-details > div { display: flex; gap: 10px; flex-wrap: wrap; }
.mumu-capture-details b { min-width: 90px; }
.mumu-capture-details p { grid-column: 1 / -1; margin: 4px 0 0; }

.page-card {
    border-radius: 12px;
}

.page-header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    margin-bottom: 20px;
}

.page-title {
    font-size: 20px;
    font-weight: 600;
    color: var(--color-text);
    margin-bottom: 4px;
}

.auto-refresh-line {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 4px 0 0;
    font-size: 12px;
    color: var(--color-text-secondary);
}

.auto-refresh-meta {
    color: var(--color-text-tertiary, var(--color-text-secondary));
}

.auto-refresh-error {
    color: #c0392b;
}

.page-desc {
    font-size: 13px;
    color: var(--color-text-secondary);
}

.search-input {
    margin-bottom: 20px;
}

.battle-stat-note {
    margin: -10px 0 16px;
    color: var(--color-text-secondary);
    font-size: 12px;
}

.member-list {
    display: flex;
    flex-direction: column;
    gap: 12px;
}

.member-card {
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 10px;
    padding: 16px 20px;
    transition: box-shadow 0.2s, transform 0.2s;

    &:hover {
        box-shadow: 0 4px 12px rgba(0, 0, 0, 0.08);
        transform: translateY(-1px);
    }
}

.member-header {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 12px;
}

.member-name {
    font-size: 16px;
    font-weight: 600;
    color: var(--color-text);
}

.member-stats {
    margin-top: 4px;
}

.stat-item {
    display: flex;
    flex-direction: column;
    gap: 2px;
}

.stat-label {
    font-size: 12px;
    color: var(--color-text-secondary);
}

.stat-value {
    font-size: 14px;
    color: var(--color-text);
    font-weight: 500;

    &.highlight {
        color: var(--color-accent);
    }
}
</style>
