import { useState } from 'react';
import { asList, fmtTime, pick, statusLabel, statusTone } from '../lib/api';
import { Badge, Card, DataTable, PageHead, StateBox, useFetch } from '../components/ui';

type Row = Record<string, any>;

const tabs = [
  { id: 'listeners', label: '监听端口', path: '/network/listeners' },
  { id: 'sites', label: '站点与证书', path: '/network/sites' },
  { id: 'findings', label: '风险', path: '/security/findings' },
  { id: 'baselines', label: '端口基线', path: '/security/baselines' },
  { id: 'audit', label: '审计', path: '/security/audit' },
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

function certExpiry(input: unknown): React.ReactNode {
  if (!input) return '未知';
  const timestamp = new Date(String(input)).getTime();
  if (!Number.isFinite(timestamp)) return '未知';
  const days = Math.ceil((timestamp - Date.now()) / 86400000);
  if (days <= 7) return <Badge tone="danger">证书即将到期（{days}天）</Badge>;
  if (days <= 14) return <Badge tone="warning">证书即将到期（{days}天）</Badge>;
  return `${time(input)}（剩余 ${days} 天）`;
}

export function NetworkPage() {
  const [tab, setTab] = useState(tabs[0].id);
  const active = tabs.find((item) => item.id === tab) ?? tabs[0];
  const { data, error, loading, reload } = useFetch(active.path, [tab]);
  const certs = useFetch(tab === 'sites' ? '/network/certificates' : null, [tab]);
  const certByDomain = new Map(
    rowsOf(certs.data, 'items', 'data').map((row) => [String(field(row, 'domain')), row]),
  );
  const items = rowsOf(data, 'items', 'data', tab).map((row) =>
    tab === 'sites'
      ? { ...row, expires_at: field(row, 'expires_at') ?? certByDomain.get(String(field(row, 'domain')))?.expires_at }
      : row,
  );

  const listenerColumns = [
    {
      key: 'address',
      title: '地址:端口',
      render: (row: Row) => (
        <span className="mono" style={{ overflowWrap: 'anywhere' }}>
          {text(field(row, 'address', 'bind_address'))}:{text(field(row, 'port'))}
        </span>
      ),
    },
    { key: 'protocol', title: '协议', render: (row: Row) => text(field(row, 'protocol')) },
    { key: 'exposure', title: '绑定范围', render: (row: Row) => text(field(row, 'exposure', 'family')) },
    {
      key: 'process',
      title: '进程/资源',
      render: (row: Row) => text(field(row, 'process', 'resource_name')),
    },
    {
      key: 'baseline_match',
      title: '暴露面',
      render: (row: Row) => {
        const match = field(row, 'exposure');
        const label =
          match === 'loopback'
            ? '仅本机'
            : match === 'all_interfaces'
              ? '全部接口'
              : '未核验';
        return <Badge tone={match === 'loopback' ? 'success' : match === 'all_interfaces' ? 'warning' : 'neutral'}>{label}</Badge>;
      },
    },
  ];

  const siteColumns = [
    { key: 'domain', title: '域名', render: (row: Row) => text(field(row, 'domain', 'host')) },
    { key: 'listen', title: '类型', render: (row: Row) => text(field(row, 'listen', 'proxy_summary')) },
    {
      key: 'upstream_summary',
      title: '上游摘要',
      render: (row: Row) => text(field(row, 'upstream_summary', 'upstream')),
    },
    {
      key: 'certificate',
      title: '证书到期',
      render: (row: Row) => certExpiry(field(row, 'cert_expires_at', 'expires_at')),
    },
  ];

  const baselineColumns = [
    { key: 'resource', title: '用途', render: (row: Row) => text(field(row, 'resource', 'target_id', 'purpose')) },
    { key: 'protocol', title: '协议', render: (row: Row) => text(field(row, 'protocol')) },
    { key: 'port', title: '端口', render: (row: Row) => text(field(row, 'port')) },
    { key: 'bind_scope', title: '实际监听', render: (row: Row) => text(field(row, 'bind_scope', 'observed')) },
    {
      key: 'expected_reachability',
      title: '预期可达性',
      render: (row: Row) => text(field(row, 'expected_reachability', 'expected')),
    },
    {
      key: 'approval',
      title: '观测状态',
      render: (row: Row) =>
        field(row, 'observed') === 'not_listening' ? (
          <Badge tone="neutral">未监听</Badge>
        ) : (
          <Badge tone="success">监听中</Badge>
        ),
    },
  ];

  const auditColumns = [
    { key: 'created_at', title: '时间', render: (row: Row) => time(field(row, 'created_at')) },
    { key: 'actor', title: '行为人', render: (row: Row) => text(field(row, 'actor')) },
    { key: 'action', title: '动作', render: (row: Row) => text(field(row, 'action')) },
    { key: 'target', title: '目标', render: (row: Row) => text(field(row, 'target')) },
    {
      key: 'outcome',
      title: '结果',
      render: (row: Row) => badge(field(row, 'outcome', 'result')),
    },
    {
      key: 'event_id',
      title: '事件ID',
      render: (row: Row) => <span className="mono">{text(field(row, 'event_id'))}</span>,
    },
  ];

  return (
    <>
      <PageHead title="网络与安全" sub={`证据更新时间：${time(field((data ?? {}) as Row, 'observed_at', 'updated_at'))}`} />
      <div className="tabs" role="tablist" aria-label="网络与安全">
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

      {tab === 'findings' ? (
        loading ? (
          <StateBox kind="loading" title="正在读取风险数据" />
        ) : (
          <>
            {error && (
              <StateBox
                kind="error"
                title="风险接口不可用"
                detail={String(error)}
                onRetry={reload}
              />
            )}
            {items.some((row) => /iptables/i.test(`${field(row, 'title')} ${field(row, 'description')} ${field(row, 'detail')}`)) ? null : (
              <Card>
                <h3>本机 iptables INPUT 全放行</h3>
                <Badge tone="warning">已知风险（设计基线）</Badge>
                <p>
                  当前公网过滤主要依赖 OCI 安全列表；OCI 有效规则与外部可达性以核验证据为准，未核验显示未知。
                </p>
              </Card>
            )}
            {items.map((row, index) => (
              <Card key={text(field(row, 'id', 'finding_id'), `finding-${index}`)}>
                <h3>{text(field(row, 'title'))}</h3>
                <div>{badge(field(row, 'severity'))}</div>
                <p>{text(field(row, 'description', 'detail'))}</p>
                <p>状态：{text(field(row, 'status'))}</p>
                <p>
                  首次发现：{time(field(row, 'first_seen_at'))}；最近发现：{time(field(row, 'last_seen_at'))}
                </p>
              </Card>
            ))}
            {!error && items.length === 0 && (
              <StateBox kind="empty" title="暂无接口风险记录" />
            )}
          </>
        )
      ) : loading ? (
        <StateBox kind="loading" title="正在读取数据" />
      ) : error ? (
        <StateBox
          kind="error"
          title={tab === 'audit' ? '审计数据不可用（可能无权限）' : '数据源不可用'}
          detail={String(error)}
          onRetry={reload}
        />
      ) : tab === 'listeners' ? (
        <DataTable
          columns={listenerColumns}
          rows={items}
          rowKey={(row: Row) => text(field(row, 'id', 'address', 'bind_address')) + text(field(row, 'port'))}
          emptyText="暂无监听记录"
        />
      ) : tab === 'sites' ? (
        <DataTable
          columns={siteColumns}
          rows={items}
          rowKey={(row: Row) => text(field(row, 'id', 'domain', 'host'))}
          emptyText="暂无站点记录"
        />
      ) : tab === 'baselines' ? (
        <DataTable
          columns={baselineColumns}
          rows={items}
          rowKey={(row: Row) => text(field(row, 'id', 'resource', 'target_id'))}
          emptyText="暂无基线记录"
        />
      ) : (
        <DataTable
          columns={auditColumns}
          rows={items}
          rowKey={(row: Row) => text(field(row, 'event_id', 'id'))}
          emptyText="暂无审计记录"
        />
      )}

      <small>有监听不等于公网可达，未核验为未知。</small>
    </>
  );
}
