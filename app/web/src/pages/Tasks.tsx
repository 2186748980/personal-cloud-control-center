import { useState } from 'react';
import { asList, fmtTime, pick, statusLabel, statusTone } from '../lib/api';
import { Badge, DataTable, PageHead, StateBox, useFetch } from '../components/ui';

type Row = Record<string, any>;

const tabs = [
  { id: 'tasks', label: '计划', path: '/tasks' },
  { id: 'runs', label: '执行记录', path: '/task-runs' },
];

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

function duration(input: unknown): string {
  if (typeof input !== 'number' || !Number.isFinite(input)) return '未知';
  const minutes = Math.floor(input / 60);
  const seconds = Math.floor(input % 60);
  return `${minutes}分${seconds}秒`;
}

export function TasksPage() {
  const [tab, setTab] = useState('tasks');
  const [nameFilter, setNameFilter] = useState('');
  const current = tabs.find((item) => item.id === tab) ?? tabs[0];
  const { data, error, loading, reload } = useFetch(current.path, [tab]);
  const items = rowsOf(data, 'items', 'data', current.id);
  const filtered = items.filter((row) => {
    const name = text(field(row, 'name', 'task_name'), '');
    return !nameFilter.trim() || name.toLowerCase().includes(nameFilter.trim().toLowerCase());
  });

  const columns =
    tab === 'tasks'
      ? [
          { key: 'name', title: '名称', render: (row: Row) => text(field(row, 'name')) },
          {
            key: 'schedule',
            title: '触发源/计划',
            render: (row: Row) => text(field(row, 'schedule', 'trigger')),
          },
          {
            key: 'next_run_at',
            title: '下次运行',
            render: (row: Row) => {
              const next = field(row, 'next_run_at');
              const timezone = field(row, 'timezone');
              return `${time(next)}${timezone ? ` (${timezone})` : ''}`;
            },
          },
          {
            key: 'last_result',
            title: '最近结果',
            render: (row: Row) => badge(field(row, 'last_result', 'last_status')),
          },
          {
            key: 'last_success_at',
            title: '最近成功',
            render: (row: Row) => time(field(row, 'last_success_at')),
          },
          {
            key: 'lock_state',
            title: '运行锁',
            render: (row: Row) => {
              const lock = field(row, 'lock_state');
              if (lock === 'locked') return <Badge tone="warning">已有任务执行</Badge>;
              if (lock === 'free') return '空闲';
              return '未知';
            },
          },
        ]
      : [
          {
            key: 'task_name',
            title: '任务名',
            render: (row: Row) => text(field(row, 'task_name', 'name')),
          },
          {
            key: 'status',
            title: '状态',
            render: (row: Row) =>
              field(row, 'status') === 'skipped_locked' ? (
                <Badge tone="neutral">已有任务执行，本次未启动</Badge>
              ) : (
                badge(field(row, 'status'))
              ),
          },
          {
            key: 'started_at',
            title: '开始',
            render: (row: Row) => time(field(row, 'started_at')),
          },
          {
            key: 'finished_at',
            title: '结束',
            render: (row: Row) => time(field(row, 'finished_at')),
          },
          {
            key: 'duration_seconds',
            title: '耗时',
            render: (row: Row) => duration(field(row, 'duration_seconds')),
          },
        ];

  return (
    <>
      <PageHead
        title="任务"
        sub="尚未接入真实任务源。P0 只观察，不提供执行按钮；无执行记录不等于任务未部署。"
        actions={<Badge tone="warning">示例数据</Badge>}
      />
      <div className="tabs" role="tablist" aria-label="任务视图">
        {tabs.map((item) => (
          <button
            key={item.id}
            type="button"
            role="tab"
            aria-selected={tab === item.id}
            className={tab === item.id ? 'tab active' : 'tab'}
            onClick={() => setTab(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
      <label>
        名称筛选
        <input
          type="search"
          value={nameFilter}
          onChange={(event) => setNameFilter(event.target.value)}
          placeholder="筛选任务名称"
        />
      </label>

      {loading ? (
        <StateBox kind="loading" title="正在读取数据" />
      ) : error ? (
        <StateBox kind="error" title="数据源不可用" detail={String(error)} onRetry={reload} />
      ) : (
        <DataTable
          columns={columns}
          rows={filtered}
          rowKey={(row: Row) => text(field(row, 'id', 'task_id', 'name', 'task_name'))}
          emptyText={tab === 'runs' ? '暂无执行记录' : '暂无任务计划'}
        />
      )}
    </>
  );
}
