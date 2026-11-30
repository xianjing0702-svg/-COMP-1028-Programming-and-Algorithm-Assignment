import { createRouter, createWebHashHistory } from 'vue-router';
import TeamUser from './pages/TeamUser.vue';
import Task from './pages/Task.vue';
import GroupWu from './pages/GroupWu.vue';
import SelectDb from './pages/SelectDb.vue';
import PullReport from './pages/PullReport.vue';
import Logs from './pages/Logs.vue';
import NpcapHelp from './pages/NpcapHelp.vue';
import Debug from './pages/Debug.vue';
import Book from './pages/Book.vue';
import NetData from './pages/NetData.vue';
import RuntimeDiagnostics from './pages/RuntimeDiagnostics.vue';
import ActiveQuery from './pages/ActiveQuery.vue';
import DatabaseHealth from './pages/DatabaseHealth.vue';
import PacketConfig from './pages/PacketConfig.vue';
import Leaderboard from './pages/Leaderboard.vue';
import BattleMonitor from './pages/BattleMonitor.vue';
import ReferenceQuery from './pages/ReferenceQuery.vue';
import MumuAutomation from './pages/MumuAutomation.vue';
import FastEntry from './pages/FastEntry.vue';
import AllianceBattleRecord from './pages/AllianceBattleRecord.vue';
import SpartanQuery from './pages/SpartanQuery.vue';
import PersonalExchangeRatio from './pages/PersonalExchangeRatio.vue';
import ActiveScore from './pages/ActiveScore.vue';
import BattleReportQuery from './pages/BattleReportQuery.vue';
import BattleReportAnalytics from './pages/BattleReportAnalytics.vue';
import LocationMainForce from './pages/LocationMainForce.vue';
import CityConfig from './pages/CityConfig.vue';
import SiegeStats from './pages/_removed/SiegeStats.vue';
import { zhCN } from './i18n/zhCN';
import { refreshFeatureUnlockState } from './utils/featureUnlock';

const routes = [
    { path: '/', redirect: '/pull-report' },
    { path: '/teamuser', name: 'teamuser', component: TeamUser, meta: { title: zhCN.menu.allianceMembers } },
    { path: '/task', name: 'task', component: Task, meta: { title: zhCN.menu.siegeTasks } },
    { path: '/groupWu', name: 'groupWu', component: GroupWu, meta: { title: zhCN.menu.groupMerit } },
    { path: '/select-db', name: 'selectDb', component: SelectDb, meta: { title: zhCN.menu.selectDatabase } },
    { path: '/pull-report', name: 'pullReport', component: PullReport, meta: { title: zhCN.menu.pullReport } },
    { path: '/logs', name: 'logs', component: Logs, meta: { title: zhCN.menu.logs } },
    { path: '/npcap-help', name: 'npcapHelp', component: NpcapHelp, meta: { title: zhCN.menu.installNpcap } },
    { path: '/debug', name: 'debug', component: Debug, meta: { title: zhCN.menu.apiDebug } },
    { path: '/book', name: 'book', component: Book, meta: { title: zhCN.menu.playerBook } },
    { path: '/netdata', name: 'netdata', component: NetData, meta: { title: zhCN.menu.networkData } },
    { path: '/runtime-diagnostics', name: 'runtimeDiagnostics', component: RuntimeDiagnostics, meta: { title: zhCN.menu.runtimeDiagnostics } },
    { path: '/active-query', name: 'activeQuery', component: ActiveQuery, meta: { title: zhCN.menu.activeQuery } },
    { path: '/database-health', name: 'databaseHealth', component: DatabaseHealth, meta: { title: zhCN.menu.databaseHealth } },
    { path: '/reference-query', name: 'referenceQuery', component: ReferenceQuery, meta: { title: zhCN.menu.referenceQuery } },
    { path: '/city-config', name: 'cityConfig', component: CityConfig, meta: { title: '城池配置' } },
    { path: '/packet-config', name: 'packetConfig', component: PacketConfig, meta: { title: zhCN.menu.packetConfig } },
    { path: '/leaderboard', name: 'leaderboard', component: Leaderboard, meta: { title: zhCN.menu.leaderboard } },
    { path: '/battle-monitor', name: 'battleMonitor', component: BattleMonitor, meta: { title: zhCN.menu.battleMonitor } },
    { path: '/battle-report-query', name: 'battleReportQuery', component: BattleReportQuery, meta: { title: zhCN.menu.battleReportQuery } },
    { path: '/battle-report-analytics', name: 'battleReportAnalytics', component: BattleReportAnalytics, meta: { title: zhCN.menu.battleReportAnalytics } },
    { path: '/location-main-force', name: 'locationMainForce', component: LocationMainForce, meta: { title: zhCN.menu.locationMainForce } },
    { path: '/battle-record', name: 'battleRecord', component: AllianceBattleRecord, meta: { title: zhCN.menu.battleRecord } },
    { path: '/spartan-query', name: 'spartanQuery', component: SpartanQuery, meta: { title: zhCN.menu.spartanQuery } },
    { path: '/personal-exchange-ratio', name: 'personalExchangeRatio', component: PersonalExchangeRatio, meta: { title: zhCN.menu.personalExchangeRatio } },
    { path: '/active-score', name: 'activeScore', component: ActiveScore, meta: { title: zhCN.menu.activeScore } },
    { path: '/mumu-automation', name: 'mumuAutomation', component: MumuAutomation, meta: { title: zhCN.menu.mumuAutomation } },
    { path: '/fast-entry', name: 'fastEntry', component: FastEntry, meta: { title: zhCN.menu.fastEntry } },
    { path: '/siege-stats', name: 'siegeStats', component: SiegeStats, meta: { title: zhCN.menu.siegeStats } },
];

const router = createRouter({
    history: createWebHashHistory(),
    routes,
});

const hiddenFeatureKeyByRouteName = {
    book: 'book',
    packetConfig: 'ops-tools',
    netdata: 'ops-tools',
    runtimeDiagnostics: 'ops-tools',
    activeQuery: 'ops-tools',
    databaseHealth: 'ops-tools',
    logs: 'ops-tools',
    cityConfig: 'ops-tools',
    debug: 'ops-tools',
};

router.beforeEach(async (to, from, next) => {
    if (to.name === 'npcapHelp') {
        next();
        return;
    }

    const selectedDb = sessionStorage.getItem('selectedDb');
    const dbFreeRoutes = new Set([
        'pullReport',
        'selectDb',
        'netdata',
        'runtimeDiagnostics',
        'activeQuery',
        'packetConfig',
        'leaderboard',
        'battleMonitor',
        'fastEntry',
        // 统计页面统一读主库（战报记录.db），不再依赖「当前选中的库」
        'battleRecord',
        'spartanQuery',
        'siegeStats',
        'activeScore',
        'groupWu',
        'task',
        'teamuser',
        'locationMainForce',
    ]);
    if (to.name !== 'selectDb' && !dbFreeRoutes.has(to.name) && !selectedDb) {
        next({ name: 'selectDb' });
        return;
    }

    const unlockState = await refreshFeatureUnlockState();
    const requiredFeatureKey = hiddenFeatureKeyByRouteName[to.name];
    if (requiredFeatureKey && !(unlockState.all || unlockState.keys.includes(requiredFeatureKey))) {
        next({ name: 'index' });
        return;
    }

    next();
});

export default router;
