import { useState } from 'react';
import { asList, fmtBytes, fmtTime, pick, statusLabel, statusTone } from '../lib/api';
import { Badge, DataTable, PageHead, StateBox, useFetch } from '../components/ui';

type Row = Record<string, any>;

const tabs = [
  { id: 'containers', label: '容器', path: '/docker/containers' },
  { id: 'projects', label: 'Compose项目', path: '/docker/projects' },
  { id: 'images', label: '镜像', path: '/docker/images' },
  { id: 'networks', label: '网络', path: '/docker/networks' },
  { id: 'volumes', label: '卷', path: '/docker/volumes' },
];

function value(row: Row, ...keys: string[]): any {
  return pick(row, ...keys);
}

function display(input: unknown, fallback = '未知'): string {
  if (input === null || input === undefined || input === '') return fallback;
  if (typeof input === 'boolean') return input ? '是' : '否';
  return String(input);
}

function time(input: unknown): string {
  return input ? fmtTime(input) : '未知';
}

function stateBadge(input: unknown): React.ReactNode {
  return <Badge tone={statusTone(input)}>{statusLabel(input)}</Badge>;
}

function getRows(data: unknown, ...keys: string[]): Row[] {
  return asList(data, ...keys) as Row[];
}

export default function DockerPage() {
  const [tab, setTab] = useState(tabs[0].id);
  const [nameFilter, setNameFilter] = useState('');
  const activeTab = tabs.find((item) => item.id === tab) ?? tabs[0];
  const { data, error, loading, reload } = useFetch(activeTab.path, [tab]);

  const rows = getRows(data, 'items', 'data', tab);
  const filteredRows =
    tab === 'containers' && nameFilter.trim()
      ? rows.filter((row) =>
          display(value(row, 'name'), '').toLowerCase().includes(nameFilter.trim().toLowerCase()),
        )
      : rows;

  let columns: { key: string; title: string; render?: (row: Row) => React.ReactNode }[] = [];

  if (tab === 'containers') {
    columns = [
      { key: 'name', title: '名称', render: (row) => display(value(row, 'name')) },
      {
        key: 'status',
        title: '运行状态',
        render: (row) => stateBadge(value(row, 'status', 'state')),
      },
      {
        key: 'health',
        title: '健康检查',
        render: (row) => {
          const health = value(row, 'health', 'health_state');
          return health === 'not_configured' || !health ? (
            '未配置'
          ) : (
            stateBadge(health)
          );
        },
      },
      { key: 'image', title: '镜像', render: (row) => display(value(row, 'image')) },
      {
        key: 'ports',
        title: '端口',
        render: (row) => {
          const ports = value(row, 'ports');
          return Array.isArray(ports)
            ? ports.map((port) => (typeof port === 'string' ? port : display(port?.summary ?? port?.published_port ?? port?.private_port))).join(', ') || '未提供'
            : display(value(row, 'port_summary'));
        },
      },
      { key: 'app_name', title: '所属应用', render: (row) => display(value(row, 'app_name', 'compose_project')) },
      { key: 'observed_at', title: '观测时间', render: (row) => time(value(row, 'observed_at')) },
    ];
  } else if (tab === 'projects') {
    columns = [
      { key: 'name', title: '名称', render: (row) => display(value(row, 'name')) },
      { key: 'status', title: '状态', render: (row) => stateBadge(value(row, 'status', 'state')) },
      {
        key: 'service_count',
        title: '服务数',
        render: (row) => {
          const count = value(row, 'service_count');
          const services = value(row, 'services');
          return count ?? (Array.isArray(services) ? services.length : '未知');
        },
      },
      { key: 'observed_at', title: '观测时间', render: (row) => time(value(row, 'observed_at')) },
    ];
  } else if (tab === 'images') {
    columns = [
      {
        key: 'name',
        title: '仓库:标签',
        render: (row) => {
          const repository = value(row, 'repository');
          const tag = value(row, 'tag');
          return display(repository && tag ? `${repository}:${tag}` : value(row, 'name', 'repository'));
        },
      },
      {
        key: 'size',
        title: '大小',
        render: (row) => {
          const size = value(row, 'size_bytes', 'size');
          return size === undefined || size === null ? '未知' : fmtBytes(size);
        },
      },
      { key: 'created_at', title: '创建时间', render: (row) => time(value(row, 'created_at', 'created')) },
    ];
  } else if (tab === 'networks') {
    columns = [
      { key: 'name', title: '名称', render: (row) => display(value(row, 'name')) },
      { key: 'driver', title: '驱动', render: (row) => display(value(row, 'driver')) },
      { key: 'scope', title: '范围', render: (row) => display(value(row, 'scope')) },
      { key: 'internal', title: '内部', render: (row) => display(value(row, 'internal')) },
    ];
  } else {
    columns = [
      { key: 'name', title: '名称', render: (row) => display(value(row, 'name')) },
      { key: 'driver', title: '驱动', render: (row) => display(value(row, 'driver')) },
      {
        key: 'scope',
        title: '范围',
        render: (row) => display(value(row, 'scope')),
      },
      { key: 'created_at', title: '创建时间', render: (row) => time(value(row, 'created_at', 'created')) },
    ];
  }

  return (
    <>
      <PageHead title="Docker" sub="容器与 Docker 资源的只读观测。" />
      <div className="tabs" role="tablist" aria-label="Docker资源">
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

      {tab === 'containers' && (
        <label>
          名称筛选
          <input
            type="search"
            value={nameFilter}
            onChange={(event) => setNameFilter(event.target.value)}
            placeholder="筛选容器名称"
          />
        </label>
      )}
      {tab === 'volumes' && <p>卷只显示元数据，不浏览内容。</p>}

      {loading ? (
        <StateBox kind="loading" title="正在读取数据" />
      ) : error ? (
        <StateBox
          kind="error"
          title="数据源不可用"
          detail={String(error)}
          onRetry={reload}
        />
      ) : (
        <DataTable
          columns={columns}
          rows={filteredRows}
          rowKey={(row: Row) => display(value(row, 'id', 'name'))}
          emptyText="暂无数据"
        />
      )}
    </>
  );
}
