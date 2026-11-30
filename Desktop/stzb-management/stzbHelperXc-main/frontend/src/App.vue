<script setup>
import { h, computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NMessageProvider, NDialogProvider, NConfigProvider, NLayout, NLayoutSider, NLayoutContent, NMenu, NIcon, NButton, NDropdown, NModalProvider } from 'naive-ui'
import { zhCN as naiveZhCN, dateZhCN, darkTheme } from 'naive-ui'
import { Users, Swords, Moon, Sun, Clock3, BarChart3, Trophy, MousePointerClick, FileText, Zap, LibraryBig, MapPin, RefreshCw } from 'lucide-vue-next'
import { THEME_MODES, useThemeStore } from './stores/theme'
import { zhCN } from './i18n/zhCN'
import { featureUnlockState, refreshFeatureUnlockState } from './utils/featureUnlock'
import { licenseGateState, refreshLicenseGate } from './utils/licenseGate'

import TitleBar from './components/TitleBar.vue'
import LicenseGate from './components/LicenseGate.vue'
import { OneKeyStart, OneKeyStop, OneKeyState } from '../wailsjs/go/main/App'

const oneKeyBusy = ref(false)
const oneKey = ref({ running: false, pages: 0, reports: 0, pending: 0, message: '未开始', position_text: '' })
let oneKeyTimer = null
async function refreshOneKey() {
    try {
        oneKey.value = JSON.parse(await OneKeyState())
    } catch (e) {
        // 忽略轮询错误
    }
}
async function toggleOneKey() {
    oneKeyBusy.value = true
    try {
        if (oneKey.value.running) await OneKeyStop()
        else await OneKeyStart()
        await new Promise((r) => setTimeout(r, 800))
        await refreshOneKey()
    } finally {
        oneKeyBusy.value = false
    }
}
onMounted(() => {
    refreshOneKey()
    oneKeyTimer = setInterval(refreshOneKey, 3000)
})
onUnmounted(() => {
    if (oneKeyTimer) clearInterval(oneKeyTimer)
})

const route = useRoute()
const router = useRouter()
const themeStore = useThemeStore()

const routerReady = ref(false)
router.isReady().then(() => { routerReady.value = true })

const activeKey = computed(() => {
    const path = route.path
    if (path === '/') return 'index'
    return path.replace('/', '')
})

const isFullscreenPage = computed(() => route.path === '/select-db' || route.path === '/npcap-help')

function renderIcon(icon) {
    return () => h(NIcon, null, { default: () => h(icon, { size: 18 }) })
}

const hiddenFeatureKeyByMenuKey = {
    book: 'book',
    'ops-tools': 'ops-tools',
}

const allMenuOptions = [
    { label: zhCN.menu.pullReport, key: 'pull-report', icon: renderIcon(RefreshCw) },
    { label: zhCN.menu.selectDatabase, key: 'select-db', icon: renderIcon(LibraryBig) },
    { label: zhCN.menu.allianceMembers, key: 'teamuser', icon: renderIcon(Users) },
    { label: zhCN.menu.battleRecord, key: 'battle-record', icon: renderIcon(FileText) },
    { label: zhCN.menu.siegeStats, key: 'siege-stats', icon: renderIcon(Swords) },
    { label: zhCN.menu.siegeTasks, key: 'task', icon: renderIcon(FileText) },
    { label: zhCN.menu.activeScore, key: 'active-score', icon: renderIcon(Trophy) },
    { label: zhCN.menu.groupMerit, key: 'groupWu', icon: renderIcon(Swords) },
    { label: zhCN.menu.spartanQuery, key: 'spartan-query', icon: renderIcon(Swords) },
    { label: zhCN.menu.locationMainForce, key: 'location-main-force', icon: renderIcon(MapPin) },
    { label: zhCN.menu.fastEntry, key: 'fast-entry', icon: renderIcon(Zap) },
]

const canAccessMenuKey = (menuKey) => {
    const featureKey = hiddenFeatureKeyByMenuKey[menuKey]
    if (!featureKey) return true
    return featureUnlockState.value.all || featureUnlockState.value.keys.includes(featureKey)
}

const menuOptions = computed(() => {
    return allMenuOptions.filter(item => canAccessMenuKey(item.key))
})

let licenseRefreshTimer = 0

onMounted(() => {
    refreshLicenseGate()
    refreshFeatureUnlockState()
    // 运行中每 5 分钟复核一次授权：到期后会把 LicenseGate 重新弹出来。
    licenseRefreshTimer = window.setInterval(() => {
        refreshLicenseGate()
    }, 5 * 60 * 1000)
})

onUnmounted(() => {
    if (licenseRefreshTimer) {
        window.clearInterval(licenseRefreshTimer)
        licenseRefreshTimer = 0
    }
})

const themeOptions = [
    { label: zhCN.common.followTime, key: THEME_MODES.AUTO, icon: renderIcon(Clock3) },
    { label: zhCN.common.lightMode, key: THEME_MODES.LIGHT, icon: renderIcon(Sun) },
    { label: zhCN.common.darkMode, key: THEME_MODES.DARK, icon: renderIcon(Moon) }
]

const themeButtonTitle = computed(() => {
    if (themeStore.mode === THEME_MODES.AUTO) {
        return themeStore.isDark ? zhCN.common.followTimeDark : zhCN.common.followTimeLight
    }
    return themeStore.isDark ? zhCN.common.darkMode : zhCN.common.lightMode
})

const handleMenuUpdate = (key) => {
    router.push(key === 'index' ? '/' : `/${key}`)
}

const handleThemeSelect = (key) => {
    themeStore.setMode(key)
}

const themeOverrides = computed(() => ({
    common: {
        primaryColor: themeStore.isDark ? '#e5e5e5' : '#3b82f6',
        primaryColorHover: themeStore.isDark ? '#d4d4d4' : '#2563eb',
        primaryColorPressed: themeStore.isDark ? '#a3a3a3' : '#1d4ed8',
        borderRadius: '8px',
        borderRadiusSmall: '6px',
        fontFamily: 'geist-sans, ui-sans-serif, system-ui, sans-serif',
    },
    Card: {
        borderRadius: '12px',
        paddingMedium: '20px',
    },
    Table: {
        borderRadius: '12px',
        thColor: themeStore.isDark ? '#262626' : '#f8f9fb',
        tdColorHover: themeStore.isDark ? '#262626' : '#f1f3f5',
    },
    Button: {
        borderRadiusMedium: '8px',
        borderRadiusSmall: '6px',
    },
    Menu: {
        borderRadius: '8px',
        itemColorActive: themeStore.isDark ? 'rgba(255, 255, 255, 0.06)' : '#eff6ff',
        itemColorActiveHover: themeStore.isDark ? 'rgba(255, 255, 255, 0.06)' : '#eff6ff',
        itemTextColorActive: themeStore.isDark ? '#ffffff' : '#3b82f6',
        itemTextColorActiveHover: themeStore.isDark ? '#ffffff' : '#3b82f6',
        itemIconColorActive: themeStore.isDark ? '#ffffff' : '#3b82f6',
        itemIconColorActiveHover: themeStore.isDark ? '#ffffff' : '#3b82f6',
    },
}))
</script>

<template>
    <n-config-provider :locale="naiveZhCN" :date-locale="dateZhCN" :theme="themeStore.isDark ? darkTheme : undefined" :theme-overrides="themeOverrides">
        <n-dialog-provider>
            <n-message-provider>
                <n-modal-provider>
                    <LicenseGate v-if="licenseGateState.checked && !licenseGateState.unlocked" />
                    <div class="app-shell" v-if="routerReady">
                        <TitleBar />
                        <n-layout v-if="!isFullscreenPage" has-sider class="app-layout">
                            <n-layout-sider
                                bordered
                                :width="220"
                                :native-scrollbar="false"
                                content-style="display: flex; flex-direction: column; height: 100%;"
                            >
                                <n-menu
                                    class="sidebar-menu"
                                    :value="activeKey"
                                    :options="menuOptions"
                                    @update:value="handleMenuUpdate"
                                />
                                <div class="sidebar-bottom">
                                    <n-dropdown
                                        trigger="click"
                                        :options="themeOptions"
                                        @select="handleThemeSelect"
                                    >
                                        <n-button quaternary circle size="small" :title="themeButtonTitle">
                                            <template #icon>
                                                <Clock3 v-if="themeStore.mode === THEME_MODES.AUTO" :size="16" />
                                                <Moon v-else-if="themeStore.isDark" :size="16" />
                                                <Sun v-else :size="16" />
                                            </template>
                                        </n-button>
                                    </n-dropdown>
                                </div>
                            </n-layout-sider>
                            <n-layout>
                                <n-layout-content
                                    :native-scrollbar="false"
                                    :class="['main-content', { 'main-content--workspace': route.path === '/mumu-automation' }]"
                                >
                                    <router-view v-slot="{ Component, route: r }">
                                        <keep-alive include="Index">
                                            <component :is="Component" :key="r.path" />
                                        </keep-alive>
                                    </router-view>
                                </n-layout-content>
                            </n-layout>
                        </n-layout>
                        <n-layout v-else class="app-layout">
                            <n-layout-content
                                :native-scrollbar="false"
                                class="main-content"
                            >
                                <router-view />
                            </n-layout-content>
                        </n-layout>
                    </div>
                </n-modal-provider>
            </n-message-provider>
        </n-dialog-provider>
    </n-config-provider>
</template>

<style scoped>
.app-shell {
    display: flex;
    flex-direction: column;
    height: 100vh;
    width: 100vw;
    overflow: hidden;
}

.app-layout {
    flex: 1;
    min-height: 0;
}

.sidebar-bottom {    margin-top: auto;
    padding: 12px 16px;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-shrink: 0;
    border-top: 1px solid var(--color-border);
}

.sidebar-menu {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 8px 8px 12px;
}

.sidebar-menu::-webkit-scrollbar {
    width: 6px;
}

.sidebar-menu::-webkit-scrollbar-thumb {
    background: var(--color-border);
    border-radius: 999px;
}

.main-content {
    padding: 24px;
    background: var(--color-bg);
    min-height: 100%;
}

.main-content--workspace {
    padding: 18px;
}

:deep(.n-layout-scroll-container) {
    background: var(--color-bg);
}

.one-key-fab {
    position: fixed;
    right: 20px;
    bottom: 20px;
    z-index: 9999;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 40px;
    padding: 0 18px;
    border-radius: 999px;
    border: 1px solid rgba(255, 255, 255, 0.16);
    background: #e5e5e5;
    color: #111;
    font-size: 13px;
    font-weight: 600;
    cursor: pointer;
    box-shadow: 0 10px 28px rgba(0, 0, 0, 0.45);
}

.one-key-fab:disabled {
    opacity: 0.6;
    cursor: default;
}

.one-key-dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: #9ca3af;
}

.one-key-dot.on {
    background: #ef4444;
    box-shadow: 0 0 0 4px rgba(239, 68, 68, 0.2);
}

.one-key {
    position: fixed;
    right: 24px;
    bottom: 24px;
    z-index: 2000;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 6px;
    padding: 12px;
    border: 1px solid var(--color-border);
    border-radius: 14px;
    background: var(--color-card, rgba(20, 20, 20, 0.92));
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35);
}

.one-key .n-button {
    min-width: 132px;
}

.one-key-tip {
    font-size: 12px;
    color: var(--color-text-secondary, #9ca3af);
    text-align: right;
}
</style>
