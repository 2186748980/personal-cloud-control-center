import { useState } from 'react';
import { asList, fmtTime, pick, statusLabel, statusTone } from '../lib/api';
import { Badge, DataTable, KV, PageHead, StateBox, useFetch } from '../components/ui';

type Row = Record<string, any>;

function field(row: Row, ...keys: string[]): any {
  return pick(row, ...keys);
}

function text(input: unknown, fallback = '未知'): string {
  return input === null || input === undefined || input === '' ? fallback : String(input);
}

function time(input: unknown): string {
  return input ? fmtTime(input) : '未知';
}

function badge(input: unknown): React.ReactNode {
  return <Badge tone={statusTone(input)}>{statusLabel(input)}</Badge>;
}

function rowsOf(data: unknown, ...keys: string[]): Row[] {
  return asList(data, ...keys) as Row[];
}

function uptime(input: unknown): string {
  if (typeof input !== 'number' || !Number.isFinite(input)) return '未知';
  const days = Math.floor(input / 86400);
  const hours = Math.floor((input % 86400) / 3600);
  return `${days}天 ${hours}小时`;
}

export function SystemPage() {
  const [tab, setTab] = useState<'units' | 'timers'>('units');
  const [channel, setChannel] = useState('all');
  const [nameFilter, setNameFilter] = useState('');
  const host = useFetch('/system/host');
  const endpoint = tab === 'units' ? '/system/units' : '/system/timers';
  const listing = useFetch(endpoint, [tab]);

  const hostData = (host.data ?? {}) as Row;
  const hostRow = (field(hostData, 'host') ?? hostData) as Row;
  const items = rowsOf(listing.data, 'items', 'data', tab);
  const filtered = items.filter((row) => {
    const name = text(field(row, 'name', 'unit'), '');
    const rowChannel = text(field(row, 'channel', 'scope'), '').toLowerCase();
    return (
      (tab !== 'units' || channel === 'all' || rowChannel === channel) &&
      (!nameFilter.trim() || name.toLowerCase().includes(nameFilter.trim().toLowerCase()))
    );
  });

  const columns =
    tab === 'units'
      ? [
          { key: 'name', title: '单元名', render: (row: Row) => text(field(row, 'name', 'unit')) },
          {
            key: 'channel',
            title: '通道',
            render: (row: Row) => badge(field(row, 'channel', 'scope')),
          },
          {
            key: 'active_state',
            title: '状态',
            render: (row: Row) => {
              const active = field(row, 'active_state', 'active');
              const sub = field(row, 'sub_state', 'sub');
              return badge([active, sub].filter(Boolean).join(' / ') || 'unknown');
            },
          },
          {
            key: 'unit_file_state',
            title: '加载状态',
            render: (row: Row) => text(field(row, 'unit_file_state', 'enabled', 'load')),
          },
          {
            key: 'app_name',
            title: '描述',
            render: (row: Row) => text(field(row, 'app_name', 'description')),
          },
          {
            key: 'changed',
            title: '最近变化',
            render: (row: Row) => time(field(row, 'state_changed_at', 'observed_at')),
          },
        ]
      : [
          { key: 'name', title: '名称', render: (row: Row) => text(field(row, 'name', 'unit')) },
          {
            key: 'next_run_at',
            title: '下次执行',
            render: (row: Row) => {
              const next = field(row, 'next_run_at', 'next_elapse');
              const timezone = field(row, 'timezone');
              return `${time(next)}${timezone ? ` (${timezone})` : ''}`;
            },
          },
          {
            key: 'last_run_at',
            title: '上次触发',
            render: (row: Row) => time(field(row, 'last_run_at', 'last_trigger', 'last')),
          },
          {
            key: 'service',
            title: '关联服务',
            render: (row: Row) => text(field(row, 'unit', 'service')),
          },
          {
            key: 'channel',
            title: '通道',
            render: (row: Row) => badge(field(row, 'channel', 'scope')),
          },
        ];

  return (
    <>
      <PageHead title="系统" sub="主机信息、systemd 单元与定时器的只读观测。" />
      {host.loading ? (
        <StateBox kind="loading" title="正在读取主机信息" />
      ) : host.error ? (
        <StateBox kind="error" title="主机数据源不可用" detail={String(host.error)} onRetry={host.reload} />
      ) : (
        <KV
          items={[
            ['主机名', text(field(hostRow, 'hostname', 'host_name'))],
            ['系统', text(field(hostRow, 'os', 'pretty_name'))],
            ['架构', text(field(hostRow, 'arch'))],
            ['内核', text(field(hostRow, 'kernel'))],
            ['运行时长', uptime(field(hostRow, 'uptime_seconds'))],
            ['观测时间', time(field(hostRow, 'observed_at'))],
          ]}
        />
      )}

      <div className="tabs" role="tablist" aria-label="系统资源">
        {(['units', 'timers'] as const).map((item) => (
          <button
            key={item}
            type="button"
            role="tab"
            aria-selected={tab === item}
            className={tab === item ? 'tab active' : 'tab'}
            onClick={() => setTab(item)}
          >
            {item === 'units' ? 'Units' : 'Timers'}
          </button>
        ))}
      </div>

      <div>
        {tab === 'units' && (
          <label>
            通道
            <select value={channel} onChange={(event) => setChannel(event.target.value)}>
              <option value="all">全部</option>
              <option value="system">system</option>
              <option value="user">user</option>
            </select>
          </label>
        )}
        <label>
          名称筛选
          <input
            type="search"
            value={nameFilter}
            onChange={(event) => setNameFilter(event.target.value)}
            placeholder="筛选名称"
          />
        </label>
      </div>

      {listing.loading ? (
        <StateBox kind="loading" title="正在读取数据" />
      ) : listing.error ? (
        <StateBox kind="error" title="数据源不可用" detail={String(listing.error)} onRetry={listing.reload} />
      ) : (
        <DataTable
          columns={columns}
          rows={filtered}
          rowKey={(row: Row) => text(field(row, 'id', 'name', 'unit'))}
          emptyText="暂无数据"
        />
      )}
    </>
  );
}
