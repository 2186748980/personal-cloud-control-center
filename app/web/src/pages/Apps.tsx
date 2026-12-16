import { useMemo, useState } from 'react';
import {
  asList,
  fmtAgo,
  fmtTime,
  pick,
  statusLabel,
  statusTone,
  unwrap,
} from '../lib/api';
import { Badge, Card, PageHead, StateBox, useFetch } from '../components/ui';

type Dict = Record<string, unknown>;

function objectOf(value: unknown): Dict {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Dict)
    : {};
}

function valueOf(value: unknown, ...keys: string[]): unknown {
  return pick(objectOf(value), ...keys);
}

function stringOf(value: unknown, fallback = ''): string {
  return typeof value === 'string' || typeof value === 'number'
    ? String(value)
    : fallback;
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

function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  const message = stringOf(valueOf(error, 'message', 'detail', 'error'));
  return message || '请求失败，请稍后重试';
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

type FilterStatus = 'all' | 'running' | 'abnormal' | 'stopped' | 'unknown';

function classifyStatus(status: unknown): Exclude<FilterStatus, 'all'> {
  const text = `${stringOf(status)} ${toneOf(status)}`.toLowerCase();

  if (
    text.includes('running') ||
    text.includes('run') ||
    text.includes('运行') ||
    text.includes('healthy')
  ) {
    return 'running';
  }

  if (
    text.includes('error') ||
    text.includes('fail') ||
    text.includes('abnormal') ||
    text.includes('degraded') ||
    text.includes('异常')
  ) {
    return 'abnormal';
  }

  if (
    text.includes('stop') ||
    text.includes('stopped') ||
    text.includes('停止')
  ) {
    return 'stopped';
  }

  return 'unknown';
}

function exposureText(value: unknown): string {
  if (typeof value === 'string' || typeof value === 'number') {
    return String(value);
  }

  const object = objectOf(value);
  const summary = valueOf(object, 'summary', 'text', 'description');
  if (summary !== undefined) return stringOf(summary);

  if (Object.keys(object).length > 0) {
    try {
      return JSON.stringify(object);
    } catch {
      return '无数据';
    }
  }

  return '无数据';
}

function appKey(app: Dict, index: number): string {
  return stringOf(
    valueOf(app, 'id'),
    `${index}-${stringOf(valueOf(app, 'name', 'display_name'), 'app')}`,
  );
}

export default function Apps() {
  const appsFetch = useFetch('/apps', []);
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState<FilterStatus>('all');
  const [expandedMembers, setExpandedMembers] = useState<Set<string>>(
    new Set(),
  );

  const root = safeUnwrap(appsFetch.data);
  const rawApps = listOf(root, 'apps');
  const apps = rawApps.map((item) => objectOf(item));

  const filteredApps = useMemo(() => {
    const normalizedQuery = query.trim().toLowerCase();

    return apps.filter((app) => {
      const name = stringOf(
        valueOf(app, 'name', 'display_name'),
        stringOf(valueOf(app, 'id')),
      ).toLowerCase();

      const matchesName =
        !normalizedQuery || name.includes(normalizedQuery);
      const matchesStatus =
        statusFilter === 'all' ||
        classifyStatus(valueOf(app, 'status', 'runtime_state')) === statusFilter;

      return matchesName && matchesStatus;
    });
  }, [apps, query, statusFilter]);

  const firstObservedAt =
    valueOf(apps[0], 'observed_at') ??
    valueOf(objectOf(root), 'observed_at');

  const toggleMembers = (key: string) => {
    setExpandedMembers((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  const renderContent = () => {
    if (appsFetch.loading && appsFetch.data === undefined) {
      return (
        <StateBox
          kind="loading"
          title="正在加载应用"
          detail="请稍候"
        />
      );
    }

    if (appsFetch.error && appsFetch.data === undefined) {
      return (
        <StateBox
          kind="error"
          title="应用加载失败"
          detail={errorMessage(appsFetch.error)}
          onRetry={appsFetch.reload}
        />
      );
    }

    if (appsFetch.data === undefined) return null;

    if (apps.length === 0) {
      return <div className="muted">暂无应用</div>;
    }

    if (filteredApps.length === 0) {
      return <div className="muted">没有符合筛选条件的应用</div>;
    }

    return (
      <div className="grid-2">
        {filteredApps.map((app, index) => {
          const key = appKey(app, index);
          const status = valueOf(app, 'status', 'runtime_state');
          const healthState = stringOf(valueOf(app, 'health_state')).toLowerCase();
          const running =
            classifyStatus(status) === 'running' ||
            stringOf(status).toLowerCase() === 'running';
          const unverified =
            running &&
            (!healthState ||
              healthState === 'not_configured' ||
              healthState === 'unknown');
          const members = listOf(app.members);
          const memberCount =
            numberOf(valueOf(app, 'member_count')) ?? members.length;
          const expanded = expandedMembers.has(key);
          const visibleMembers = expanded ? members : members.slice(0, 5);
          const url = validHttpUrl(
            valueOf(app, 'url', 'entry_url'),
          );

          return (
            <Card
              key={key}
              title={stringOf(
                valueOf(app, 'name', 'display_name'),
                stringOf(valueOf(app, 'id'), '未命名应用'),
              )}
              extra={
                <Badge
                  status={toneOf(status)}
                  label={
                    unverified
                      ? '运行，业务健康未验证'
                      : labelOf(status)
                  }
                />
              }
            >
              <div className="stack">
                <div>{stringOf(valueOf(app, 'description'), '无描述')}</div>
                <div className="small muted">
                  分类：{stringOf(valueOf(app, 'category'), '未分类')}
                </div>
                <div className="small muted">
                  暴露：{exposureText(valueOf(app, 'exposure_summary'))}
                </div>
                <div className="small muted">
                  最近观测：{safeTime(valueOf(app, 'observed_at'))}
                  {safeAgo(valueOf(app, 'observed_at'))
                    ? ` · ${safeAgo(valueOf(app, 'observed_at'))}`
                    : ''}
                </div>

                <div className="stack">
                  <div className="row wrap">
                    <strong>关联成员（{memberCount}）</strong>
                    {members.length > 5 ? (
                      <button type="button" onClick={() => toggleMembers(key)}>
                        {expanded
                          ? '收起'
                          : `展开全部（${members.length}）`}
                      </button>
                    ) : null}
                  </div>

                  {members.length === 0 ? (
                    <div className="small muted">暂无关联成员</div>
                  ) : (
                    <div className="stack">
                      {visibleMembers.map((item, memberIndex) => {
                        const member = objectOf(item);
                        return (
                          <div
                            className="row wrap"
                            key={stringOf(
                              valueOf(member, 'id'),
                              `${key}-member-${memberIndex}`,
                            )}
                          >
                            <span>
                              {stringOf(
                                valueOf(member, 'name'),
                                stringOf(valueOf(member, 'id'), '未命名成员'),
                              )}
                            </span>
                            <span className="small muted">
                              {stringOf(
                                valueOf(member, 'type', 'kind'),
                                '未知类型',
                              )}
                            </span>
                            <Badge
                              status={toneOf(valueOf(member, 'status'))}
                              label={labelOf(valueOf(member, 'status'))}
                            />
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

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
            </Card>
          );
        })}
      </div>
    );
  };

  return (
    <div className="stack">
      <PageHead
        title="应用"
        sub={
          firstObservedAt
            ? `最近观测：${safeTime(firstObservedAt)}${
                safeAgo(firstObservedAt)
                  ? ` · ${safeAgo(firstObservedAt)}`
                  : ''
              }`
            : '暂无观测时间'
        }
      />

      {appsFetch.stale && appsFetch.data !== undefined ? (
        <div className="muted small">数据已过期，显示上次成功值</div>
      ) : null}

      <div className="row wrap">
        <label>
          <span className="small muted">名称筛选</span>
          <input
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="搜索应用名称"
          />
        </label>
        <label>
          <span className="small muted">状态筛选</span>
          <select
            value={statusFilter}
            onChange={(event) =>
              setStatusFilter(event.target.value as FilterStatus)
            }
          >
            <option value="all">全部</option>
            <option value="running">运行</option>
            <option value="abnormal">异常</option>
            <option value="stopped">停止</option>
            <option value="unknown">未知</option>
          </select>
        </label>
      </div>

      <div className="small muted">应用信息仅供查看，当前页面不提供操作。</div>

      {renderContent()}
    </div>
  );
}
