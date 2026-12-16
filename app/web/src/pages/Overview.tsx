import { useEffect, useMemo, useState } from 'react';
import {
  apiSend,
  asList,
  fmtAgo,
  fmtBytes,
  fmtPct,
  fmtTime,
  pick,
  statusLabel,
  statusTone,
  unwrap,
} from '../lib/api';
import {
  Badge,
  Bar,
  Card,
  PageHead,
  Sparkline,
  StateBox,
  KV,
  useFetch,
} from '../components/ui';

type Dict = Record<string, unknown>;

type ModuleId =
  | 'resources'
  | 'host'
  | 'level'
  | 'apps'
  | 'tasks'
  | 'changes';

type ModulePreference = {
  id: ModuleId;
  visible: boolean;
};

const MODULES: Array<{ id: ModuleId; label: string }> = [
  { id: 'resources', label: '资源指标' },
  { id: 'host', label: '主机摘要' },
  { id: 'level', label: '等级加速' },
  { id: 'apps', label: '应用快捷入口' },
  { id: 'tasks', label: '近期任务' },
  { id: 'changes', label: '近期变化' },
];

const DEFAULT_MODULES: ModulePreference[] = MODULES.map(({ id }) => ({
  id,
  visible: true,
}));

function objectOf(value: unknown): Dict {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Dict)
    : {};
}

function valueOf(value: unknown, ...keys: string[]): unknown {
  return pick(objectOf(value), ...keys);
}

function stringOf(value: unknown, fallback: string | number = ''): string {
  return typeof value === 'string' || typeof value === 'number'
    ? String(value)
    : String(fallback);
}

function numberOf(value: unknown): number | undefined {
  if (typeof value === 'number' && Number.isFinite(value)) return value;
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : undefined;
  }
  return undefined;
}

function listOf(value: unknown, ...keys: string[]): unknown[] {
  try {
    return asList(value, ...keys) as unknown[];
  } catch {
    if (Array.isArray(value)) return value;
    return [];
  }
}

function safeUnwrap(value: unknown): unknown {
  try {
    return unwrap(value);
  } catch {
    return value;
  }
}

function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  const message = stringOf(valueOf(error, 'message', 'detail', 'error'));
  return message || '请求失败，请稍后重试';
}

function safeTime(value: unknown): string {
  if (!value) return '无数据';
  try {
    return fmtTime(value as never);
  } catch {
    return stringOf(value, '无数据');
  }
}

function safeAgo(value: unknown): string {
  if (!value) return '';
  try {
    return fmtAgo(value as never);
  } catch {
    return '';
  }
}

function safeBytes(value: unknown): string {
  const n = numberOf(value);
  if (n === undefined) return '无数据';
  try {
    return fmtBytes(n);
  } catch {
    return `${n} B`;
  }
}

function safePercent(value: unknown): string {
  const n = numberOf(value);
  if (n === undefined) return '无数据';
  try {
    return fmtPct(n);
  } catch {
    return `${n}%`;
  }
}

function toneOf(status: unknown): string {
  try {
    return stringOf(statusTone(stringOf(status)), stringOf(status, 'unknown'));
  } catch {
    return stringOf(status, 'unknown');
  }
}

function labelOf(status: unknown): string {
  try {
    return stringOf(statusLabel(stringOf(status)), stringOf(status, '未知'));
  } catch {
    return stringOf(status, '未知');
  }
}

function pointsOf(series: unknown): number[] {
  return listOf(series)
    .map((item) => {
      if (typeof item === 'number') return item;
      return numberOf(valueOf(item, 'v', 'value', 'y'));
    })
    .filter((item): item is number => item !== undefined);
}

function formatUptime(seconds: unknown): string {
  const value = numberOf(seconds);
  if (value === undefined) return '无数据';

  const totalHours = Math.floor(value / 3600);
  const days = Math.floor(totalHours / 24);
  const hours = totalHours % 24;

  if (days > 0) return `${days}天${hours}小时`;
  return `${hours}小时`;
}

function metricObject(metrics: unknown, name: string): Dict {
  const root = objectOf(safeUnwrap(metrics));
  const direct = objectOf(root[name]);
  if (Object.keys(direct).length > 0) return direct;

  const match = listOf(safeUnwrap(metrics)).find((item) => {
    const currentName = stringOf(valueOf(item, 'name', 'id')).toLowerCase();
    return currentName === name.toLowerCase();
  });
  if (match) return objectOf(match);

  // 后端扁平字段：cpu_percent / memory_used_gb / network_rx_mbps / trend[]
  const GB = 1024 ** 3;
  const trend = listOf(root.trend);
  const series = (key: string) =>
    trend
      .map((p) => numberOf(objectOf(p)[key]))
      .filter((v): v is number => v !== undefined);
  const num = (key: string) => numberOf(root[key]);
  switch (name) {
    case 'cpu':
      return { percent: num('cpu_percent'), series: series('cpu') };
    case 'memory': {
      const used = num('memory_used_gb');
      const total = num('memory_total_gb');
      return {
        percent: used !== undefined && total ? (used / total) * 100 : undefined,
        used_bytes: used !== undefined ? used * GB : undefined,
        total_bytes: total !== undefined ? total * GB : undefined,
        series: series('memory'),
      };
    }
    case 'disk': {
      const used = num('disk_used_gb');
      const total = num('disk_total_gb');
      return {
        percent: used !== undefined && total ? (used / total) * 100 : undefined,
        used_bytes: used !== undefined ? used * GB : undefined,
        total_bytes: total !== undefined ? total * GB : undefined,
        series: [],
      };
    }
    case 'network': {
      const rx = num('network_rx_mbps');
      const tx = num('network_tx_mbps');
      return {
        rx_bps: rx !== undefined ? (rx * 1_000_000) / 8 : undefined,
        tx_bps: tx !== undefined ? (tx * 1_000_000) / 8 : undefined,
        series: [],
      };
    }
    default:
      return {};
  }
}

function metricNumber(metric: Dict, ...keys: string[]): number | undefined {
  return numberOf(valueOf(metric, ...keys));
}

function hasMetricData(metric: Dict): boolean {
  return [
    'percent',
    'used_bytes',
    'total_bytes',
    'value',
    'rx_bps',
    'tx_bps',
  ].some((key) => metricNumber(metric, key) !== undefined);
}

function resourceCard(
  title: string,
  metric: Dict,
  valueText: string,
  percent: number | undefined,
  points: number[],
) {
  const available = hasMetricData(metric) || points.length > 0;

  return (
    <Card title={title}>
      <Bar
        label={available ? '当前使用' : '当前使用'}
        valueText={available ? valueText : '无数据'}
        percent={available ? percent ?? 0 : 0}
        tone={available ? 'primary' : 'muted'}
      />
      <div className="small muted">趋势</div>
      <Sparkline points={points} />
    </Card>
  );
}

function normalizePreferences(value: unknown): {
  revision: unknown;
  modules: ModulePreference[];
} {
  const root = objectOf(safeUnwrap(value));
  const layout = objectOf(root.layout);
  const source = listOf(root.modules).length
    ? listOf(root.modules)
    : listOf(layout.modules);

  const byId = new Map<string, boolean>();
  source.forEach((item) => {
    const id = stringOf(valueOf(item, 'id'));
    if (id) byId.set(id, valueOf(item, 'visible') !== false);
  });

  const order = source
    .map((item) => stringOf(valueOf(item, 'id')))
    .filter((id): id is ModuleId =>
      MODULES.some((module) => module.id === id),
    );

  const orderedIds = [
    ...order,
    ...MODULES.map(({ id }) => id).filter((id) => !order.includes(id)),
  ];

  return {
    revision: valueOf(root, 'revision'),
    modules: orderedIds.map((id) => ({
      id,
      visible: byId.has(id) ? Boolean(byId.get(id)) : true,
    })),
  };
}

function moduleTitle(id: ModuleId): string {
  return MODULES.find((module) => module.id === id)?.label ?? id;
}

function validHttpUrl(value: unknown): string | undefined {
  const candidate = stringOf(value).trim();
  if (!candidate) return undefined;

  try {
    const parsed = new URL(candidate);
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      return candidate;
    }
  } catch {
    return undefined;
  }

  return undefined;
}

function levelPanelUrl(baseValue: unknown): string | undefined {
  const base = stringOf(baseValue).trim();
  if (!base) return undefined;

  let token = '';
  try {
    token = window.localStorage.getItem('cc.levelToken') ?? '';
  } catch {
    token = '';
  }

  if (!token) return undefined;

  const encodedToken = encodeURIComponent(token);
  const candidate = base.includes('{token}')
    ? base.replaceAll('{token}', encodedToken)
    : `${base}${base.includes('?') ? '&' : '?'}token=${encodedToken}`;

  return validHttpUrl(candidate);
}

function StaleNote({ stale }: { stale: boolean }) {
  return stale ? (
    <div className="muted small">数据已过期，显示上次成功值</div>
  ) : null;
}

function OverviewDataState({
  data,
  error,
  loading,
  reload,
  title,
}: {
  data: unknown;
  error: unknown;
  loading: boolean;
  reload: () => void;
  title: string;
}) {
  if (loading && data === undefined) {
    return <StateBox kind="loading" title={`正在加载${title}`} detail="请稍候" />;
  }

  if (error && data === undefined) {
    return (
      <StateBox
        kind="error"
        title={`${title}加载失败`}
        detail={errorMessage(error)}
        onRetry={reload}
      />
    );
  }

  return null;
}

function ModuleControls({
  module,
  index,
  total,
  onMove,
  onToggle,
  onRestore,
  pendingRestore,
  saving,
}: {
  module: ModulePreference;
  index: number;
  total: number;
  onMove: (id: ModuleId, direction: -1 | 1) => void;
  onToggle: (id: ModuleId) => void;
  onRestore: () => void;
  pendingRestore: boolean;
  saving: boolean;
}) {
  return (
    <div className="module-edit row wrap">
      <strong>{moduleTitle(module.id)}</strong>
      <button
        type="button"
        onClick={() => onMove(module.id, -1)}
        disabled={index === 0}
      >
        上移
      </button>
      <button
        type="button"
        onClick={() => onMove(module.id, 1)}
        disabled={index === total - 1}
      >
        下移
      </button>
      <button type="button" onClick={() => onToggle(module.id)}>
        {module.visible ? '隐藏' : '恢复显示'}
      </button>
      <button type="button" onClick={onRestore}>
        {pendingRestore ? '确认恢复默认？' : '恢复默认'}
      </button>
      {saving ? <span className="muted small">保存中…</span> : null}
    </div>
  );
}

export default function Overview() {
  const overviewFetch = useFetch('/overview', []);
  const metricsFetch = useFetch('/metrics', []);
  const preferencesFetch = useFetch('/preferences/dashboard', []);

  const [editing, setEditing] = useState(false);
  const [modules, setModules] = useState<ModulePreference[]>(DEFAULT_MODULES);
  const [revision, setRevision] = useState<unknown>(undefined);
  const [preferencesInitialized, setPreferencesInitialized] = useState(false);
  const [savingPreferences, setSavingPreferences] = useState(false);
  const [preferencesSaveError, setPreferencesSaveError] = useState('');
  const [pendingRestore, setPendingRestore] = useState(false);

  useEffect(() => {
    if (preferencesInitialized || preferencesFetch.data === undefined) return;

    const parsed = normalizePreferences(preferencesFetch.data);
    setModules(parsed.modules);
    setRevision(parsed.revision);
    setPreferencesInitialized(true);
  }, [
    preferencesFetch.data,
    preferencesInitialized,
  ]);

  const overview = objectOf(safeUnwrap(overviewFetch.data));
  const metrics = safeUnwrap(metricsFetch.data);
  const anomalies = listOf(overview.anomalies);
  const visibleModules = modules.filter((module) => module.visible);

  const observedAt = valueOf(overview, 'observed_at', 'generated_at');
  const overviewState = (
    <OverviewDataState
      data={overviewFetch.data}
      error={overviewFetch.error}
      loading={overviewFetch.loading}
      reload={overviewFetch.reload}
      title="总览数据"
    />
  );
  const metricsState = (
    <OverviewDataState
      data={metricsFetch.data}
      error={metricsFetch.error}
      loading={metricsFetch.loading}
      reload={metricsFetch.reload}
      title="资源指标"
    />
  );

  const savePreferences = async (nextModules: ModulePreference[]) => {
    setSavingPreferences(true);
    setPreferencesSaveError('');

    try {
      const response = await apiSend('PUT', '/preferences/dashboard', {
        revision,
        modules: nextModules,
      });
      const result = objectOf(safeUnwrap(response));
      const nextRevision = valueOf(result, 'revision');
      if (nextRevision !== undefined) setRevision(nextRevision);
    } catch (error) {
      setPreferencesSaveError(`未保存：${errorMessage(error)}`);
    } finally {
      setSavingPreferences(false);
    }
  };

  const updateModules = (nextModules: ModulePreference[]) => {
    setModules(nextModules);
    void savePreferences(nextModules);
  };

  const moveModule = (id: ModuleId, direction: -1 | 1) => {
    const index = modules.findIndex((module) => module.id === id);
    const target = index + direction;
    if (index < 0 || target < 0 || target >= modules.length) return;

    const next = [...modules];
    [next[index], next[target]] = [next[target], next[index]];
    updateModules(next);
  };

  const toggleModule = (id: ModuleId) => {
    updateModules(
      modules.map((module) =>
        module.id === id ? { ...module, visible: !module.visible } : module,
      ),
    );
  };

  const restoreDefault = () => {
    if (!pendingRestore) {
      setPendingRestore(true);
      return;
    }

    setPendingRestore(false);
    updateModules(DEFAULT_MODULES);
  };

  const renderResources = () => {
    if (metricsFetch.data === undefined) return metricsState;

    const cpu = metricObject(metrics, 'cpu');
    const memory = metricObject(metrics, 'memory');
    const disk = metricObject(metrics, 'disk');
    const network = metricObject(metrics, 'network');

    const cpuPercent = metricNumber(cpu, 'percent');
    const memoryPercent =
      metricNumber(memory, 'percent') ??
      (() => {
        const used = metricNumber(memory, 'used_bytes');
        const total = metricNumber(memory, 'total_bytes');
        return used !== undefined && total ? (used / total) * 100 : undefined;
      })();
    const diskPercent =
      metricNumber(disk, 'percent') ??
      (() => {
        const used = metricNumber(disk, 'used_bytes');
        const total = metricNumber(disk, 'total_bytes');
        return used !== undefined && total ? (used / total) * 100 : undefined;
      })();

    const memoryUsed = metricNumber(memory, 'used_bytes');
    const memoryTotal = metricNumber(memory, 'total_bytes');
    const diskUsed = metricNumber(disk, 'used_bytes');
    const diskTotal = metricNumber(disk, 'total_bytes');
    const cpuValue =
      cpuPercent === undefined ? '无数据' : safePercent(cpuPercent);
    const memoryValue =
      memoryUsed !== undefined && memoryTotal !== undefined
        ? `${safeBytes(memoryUsed)} / ${safeBytes(memoryTotal)} · ${safePercent(
            memoryPercent,
          )}`
        : memoryPercent === undefined
          ? '无数据'
          : safePercent(memoryPercent);
    const diskValue =
      diskUsed !== undefined && diskTotal !== undefined
        ? `${safeBytes(diskUsed)} / ${safeBytes(diskTotal)} · ${safePercent(
            diskPercent,
          )}`
        : diskPercent === undefined
          ? '无数据'
          : safePercent(diskPercent);
    const rx = metricNumber(network, 'rx_bps');
    const tx = metricNumber(network, 'tx_bps');

    return (
      <>
        <StaleNote stale={Boolean(metricsFetch.stale)} />
        <div className="grid-2">
          {resourceCard(
            'CPU',
            cpu,
            cpuValue,
            cpuPercent,
            pointsOf(valueOf(cpu, 'series')),
          )}
          {resourceCard(
            '内存',
            memory,
            memoryValue,
            memoryPercent,
            pointsOf(valueOf(memory, 'series')),
          )}
          {resourceCard(
            '磁盘',
            disk,
            diskValue,
            diskPercent,
            pointsOf(valueOf(disk, 'series')),
          )}
          <Card title="网络">
            <div className="grid-2">
              <KV
                items={[
                  ['接收', rx === undefined ? '无数据' : `${safeBytes(rx)}/s`],
                  ['发送', tx === undefined ? '无数据' : `${safeBytes(tx)}/s`],
                ]}
              />
            </div>
            <div className="small muted">趋势</div>
            <Sparkline
              points={[
                ...pointsOf(valueOf(network, 'rx_series')),
                ...pointsOf(valueOf(network, 'tx_series')),
              ]}
            />
          </Card>
        </div>
      </>
    );
  };

  const renderHost = () => {
    if (overviewFetch.data === undefined) return overviewState;

    const host = objectOf(overview.host);
    const counts = objectOf(overview.counts);
    const running = valueOf(counts, 'containers_running');
    const total = valueOf(counts, 'containers_total');
    const failed = valueOf(counts, 'services_failed');
    const servicesTotal = valueOf(counts, 'services_total');

    return (
      <>
        <StaleNote stale={Boolean(overviewFetch.stale)} />
        <Card title="主机摘要">
          <div className="grid-3">
            <KV
              items={[
                ['主机名', stringOf(valueOf(host, 'hostname'), '无数据')],
                ['运行时长', formatUptime(valueOf(host, 'uptime_seconds'))],
              ]}
            />
            <KV
              items={[
                [
                  '容器',
                  running !== undefined && total !== undefined
                    ? `${running} / ${total}`
                    : '无数据',
                ],
              ]}
            />
            <KV
              items={[
                [
                  '服务状态',
                  failed !== undefined && servicesTotal !== undefined
                    ? `${failed} 个失败 / ${servicesTotal} 个`
                    : '无数据',
                ],
              ]}
            />
          </div>
        </Card>
      </>
    );
  };

  const renderLevel = () => {
    if (overviewFetch.data === undefined) return overviewState;

    const level = objectOf(
      valueOf(overview, 'level_acceleration', 'levelAcceleration'),
    );
    const services = listOf(level.services);
    const hang = objectOf(level.hang);
    const timer = objectOf(level.timer);
    const panelUrl = levelPanelUrl(valueOf(level, 'panel_url', 'base_url'));

    return (
      <>
        <StaleNote stale={Boolean(overviewFetch.stale)} />
        <Card
          title="等级加速"
          extra={
            panelUrl ? (
              <a
                className="link-blue"
                href={panelUrl}
                target="_blank"
                rel="noopener noreferrer"
              >
                打开等级加速面板
              </a>
            ) : (
              <span className="muted small">
                在设置页填写等级加速令牌后可打开面板
              </span>
            )
          }
        >
          <div className="stack">
            {services.length === 0 ? (
              <div className="muted">暂无等级加速服务数据</div>
            ) : (
              services.map((item, index) => {
                const service = objectOf(item);
                const serviceStatus = valueOf(service, 'status');
                const levelValue = valueOf(service, 'level');
                const progress = numberOf(
                  valueOf(service, 'progress_percent'),
                );

                return (
                  <div
                    className="level-row"
                    key={stringOf(
                      valueOf(service, 'id'),
                      `${index}-${stringOf(valueOf(service, 'name'))}`,
                    )}
                  >
                    <div>
                      <strong>
                        {stringOf(
                          valueOf(service, 'name'),
                          stringOf(valueOf(service, 'id'), '未命名服务'),
                        )}
                      </strong>
                      <div className="small muted">
                        {stringOf(
                          valueOf(service, 'last_result', 'detail'),
                          '无最近结果',
                        )}
                      </div>
                    </div>
                    <Badge
                      status={toneOf(serviceStatus)}
                      label={labelOf(serviceStatus)}
                    />
                    <div className="small muted">
                      最近成功：
                      {safeTime(valueOf(service, 'last_success_at'))}
                    </div>
                    <div>
                      {levelValue !== undefined || progress !== undefined ? (
                        <>
                          <div className="small">
                            等级：{stringOf(levelValue, '无数据')}
                            {progress !== undefined
                              ? ` · ${safePercent(progress)}`
                              : ''}
                          </div>
                          {progress !== undefined ? (
                            <Bar
                              label="进度"
                              valueText={safePercent(progress)}
                              percent={progress}
                              tone="primary"
                            />
                          ) : null}
                        </>
                      ) : (
                        <span className="small muted">等级数据未接入</span>
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>
          <div className="grid-2">
            <KV
              items={[
                [
                  '24 小时挂机',
                  stringOf(valueOf(hang, 'status'), '无数据'),
                ],
                [
                  '每日任务下次执行',
                  `${safeTime(valueOf(timer, 'next_run_at'))}${
                    stringOf(valueOf(timer, 'timezone'))
                      ? ` · ${stringOf(valueOf(timer, 'timezone'))}`
                      : ''
                  }`,
                ],
              ]}
            />
          </div>
        </Card>
      </>
    );
  };

  const renderApps = () => {
    if (overviewFetch.data === undefined) return overviewState;

    const apps = listOf(overview.apps);

    return (
      <>
        <StaleNote stale={Boolean(overviewFetch.stale)} />
        <div className="grid-3">
          {apps.length === 0 ? (
            <div className="muted">暂无应用</div>
          ) : (
            apps.map((item, index) => {
              const app = objectOf(item);
              const url = validHttpUrl(valueOf(app, 'url'));
              const members = valueOf(app, 'members');
              const memberCount =
                numberOf(valueOf(app, 'member_count')) ??
                (Array.isArray(members) ? members.length : undefined);

              return (
                <Card
                  key={stringOf(
                    valueOf(app, 'id'),
                    `${index}-${stringOf(valueOf(app, 'name'))}`,
                  )}
                  title={stringOf(
                    valueOf(app, 'name'),
                    stringOf(valueOf(app, 'id'), '未命名应用'),
                  )}
                  extra={
                    <Badge
                      status={toneOf(valueOf(app, 'status'))}
                      label={labelOf(valueOf(app, 'status'))}
                    />
                  }
                >
                  <div className="stack">
                    <div>{stringOf(valueOf(app, 'description'), '无描述')}</div>
                    <div className="small muted">
                      关联成员：{memberCount ?? '无数据'}
                    </div>
                    <div className="small muted">
                      最近观测：{safeTime(valueOf(app, 'observed_at'))}
                      {safeAgo(valueOf(app, 'observed_at'))
                        ? ` · ${safeAgo(valueOf(app, 'observed_at'))}`
                        : ''}
                    </div>
                    <div className="row wrap">
                      <a className="link-blue" href="#/apps">
                        查看详情
                      </a>
                      {url ? (
                        <a
                          className="link-blue"
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          打开应用 ↗
                        </a>
                      ) : null}
                    </div>
                  </div>
                </Card>
              );
            })
          )}
        </div>
      </>
    );
  };

  const renderTasks = () => {
    if (overviewFetch.data === undefined) return overviewState;

    const tasks = listOf(overview, 'recent_tasks', 'recentTasks');

    return (
      <>
        <StaleNote stale={Boolean(overviewFetch.stale)} />
        <Card title="近期任务">
          {tasks.length === 0 ? (
            <div className="muted">暂无近期任务记录</div>
          ) : (
            <div className="stack">
              {tasks.map((item, index) => {
                const task = objectOf(item);
                return (
                  <div className="row wrap" key={stringOf(valueOf(task, 'id'), index)}>
                    <strong>{stringOf(valueOf(task, 'name'), '未命名任务')}</strong>
                    <Badge
                      status={toneOf(valueOf(task, 'status'))}
                      label={labelOf(valueOf(task, 'status'))}
                    />
                    <span className="small muted">
                      {safeTime(
                        valueOf(task, 'finished_at', 'started_at'),
                      )}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </Card>
      </>
    );
  };

  const renderChanges = () => {
    if (overviewFetch.data === undefined) return overviewState;

    const changes = listOf(overview.recent_changes);

    return (
      <>
        <StaleNote stale={Boolean(overviewFetch.stale)} />
        <Card title="近期变化">
          {changes.length === 0 ? (
            <div className="muted">暂无近期变化</div>
          ) : (
            <div className="stack">
              {changes.map((item, index) => {
                const change = objectOf(item);
                return (
                  <div className="row wrap" key={stringOf(valueOf(change, 'id'), index)}>
                    <strong>{stringOf(valueOf(change, 'title'), '未命名变化')}</strong>
                    <span className="small muted">
                      {safeTime(valueOf(change, 'at'))}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </Card>
      </>
    );
  };

  const renderModule = (id: ModuleId) => {
    switch (id) {
      case 'resources':
        return renderResources();
      case 'host':
        return renderHost();
      case 'level':
        return renderLevel();
      case 'apps':
        return renderApps();
      case 'tasks':
        return renderTasks();
      case 'changes':
        return renderChanges();
      default:
        return null;
    }
  };

  const subText = observedAt
    ? `数据时间：${safeTime(observedAt)}${
        safeAgo(observedAt) ? ` · ${safeAgo(observedAt)}` : ''
      }`
    : overviewFetch.loading
      ? '数据加载中'
      : '暂无数据时间';

  return (
    <div className="stack">
      <PageHead
        title="总览"
        sub={subText}
        actions={
          <button type="button" onClick={() => setEditing((value) => !value)}>
            {editing ? '完成' : '编辑模块'}
          </button>
        }
      />

      {anomalies.length > 0 ? (
        <section className="anomaly-zone">
          <div className="stack">
            <h2>新增异常</h2>
            {anomalies.map((item, index) => {
              const anomaly = objectOf(item);
              return (
                <div
                  className="stack"
                  key={stringOf(valueOf(anomaly, 'id'), index)}
                >
                  <div className="row wrap">
                    <strong>{stringOf(valueOf(anomaly, 'title'), '未命名异常')}</strong>
                    <Badge
                      status={toneOf(valueOf(anomaly, 'severity'))}
                      label={labelOf(valueOf(anomaly, 'severity'))}
                    />
                  </div>
                  <div>{stringOf(valueOf(anomaly, 'summary'), '暂无摘要')}</div>
                  <div className="small muted">
                    首次发现：{safeTime(valueOf(anomaly, 'first_seen_at'))} · 最近发现：
                    {safeTime(valueOf(anomaly, 'last_seen_at'))}
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      ) : null}

      {editing && preferencesFetch.error && preferencesFetch.data === undefined ? (
        <StateBox
          kind="error"
          title="模块偏好加载失败"
          detail={errorMessage(preferencesFetch.error)}
          onRetry={preferencesFetch.reload}
        />
      ) : null}

      {editing && preferencesSaveError ? (
        <div className="muted small">{preferencesSaveError}</div>
      ) : null}

      {visibleModules.map((module) => {
        const index = modules.findIndex((item) => item.id === module.id);
        return (
          <section className="stack" key={module.id}>
            {editing ? (
              <ModuleControls
                module={module}
                index={index}
                total={modules.length}
                onMove={moveModule}
                onToggle={toggleModule}
                onRestore={restoreDefault}
                pendingRestore={pendingRestore}
                saving={savingPreferences}
              />
            ) : null}
            {renderModule(module.id)}
          </section>
        );
      })}

      {editing ? (
        <section className="stack">
          {modules
            .filter((module) => !module.visible)
            .map((module) => {
              const index = modules.findIndex((item) => item.id === module.id);
              return (
                <div className="module-edit muted row wrap" key={module.id}>
                  <span>{moduleTitle(module.id)}</span>
                  <button type="button" onClick={() => toggleModule(module.id)}>
                    恢复显示
                  </button>
                  <button
                    type="button"
                    onClick={() => moveModule(module.id, -1)}
                    disabled={index === 0}
                  >
                    上移
                  </button>
                  <button
                    type="button"
                    onClick={() => moveModule(module.id, 1)}
                    disabled={index === modules.length - 1}
                  >
                    下移
                  </button>
                </div>
              );
            })}
        </section>
      ) : null}
    </div>
  );
}
