import { useEffect, useState } from 'react';
import { apiSend, asList, fmtTime, pick, statusLabel, statusTone, unwrap } from '../lib/api';
import { Badge, Card, DataTable, PageHead, StateBox, useFetch } from '../components/ui';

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

function listOf(data: unknown, ...keys: string[]): Row[] {
  return asList(data, ...keys) as Row[];
}

function capabilitiesOf(data: unknown): Row[] {
  if (!data || typeof data !== 'object') return [];
  const object = data as Row;
  const list = field(object, 'capabilities');
  if (Array.isArray(list)) return list as Row[];
  return Object.entries(object)
    .filter(([key, value]) => !['read_only', 'phase', 'frozen'].includes(key) && value && typeof value === 'object')
    .map(([id, value]) => ({ id, ...(value as Row) }));
}

function capabilityBadge(capability: Row, parent: Row): React.ReactNode {
  if (parent.frozen || capability.frozen) return <Badge tone="warning">已冻结</Badge>;
  if (capability.enabled) return <Badge tone="success">已启用</Badge>;
  if (capability.allowed === false) return <Badge tone="neutral">未授权</Badge>;
  return <Badge tone="neutral">{capability.allowed ? '未启用' : '未授权'}</Badge>;
}

export function SettingsPage() {
  const settings = useFetch('/settings');
  const sources = useFetch('/settings/data-sources');
  const capabilities = useFetch('/capabilities');
  const auth = useFetch('/auth/me');

  const [token, setToken] = useState('');
  const [tokenSaved, setTokenSaved] = useState(false);
  const [tokenMessage, setTokenMessage] = useState('');
  const [logoutError, setLogoutError] = useState('');
  const [loggingOut, setLoggingOut] = useState(false);

  useEffect(() => {
    try {
      setTokenSaved(Boolean(window.localStorage.getItem('cc.levelToken')));
    } catch {
      setTokenSaved(false);
    }
  }, []);

  const settingsData = (settings.data ?? {}) as Row;
  const sourceRows = listOf(sources.data, 'sources', 'items', 'data');
  const capabilityData = (capabilities.data ?? {}) as Row;
  const capabilityRows = capabilitiesOf(capabilityData);
  const authData = ((auth.data as Row | null)?.user ?? auth.data ?? {}) as Row;

  const sourceColumns = [
    { key: 'name', title: '名称', render: (row: Row) => text(field(row, 'name')) },
    { key: 'status', title: '状态', render: (row: Row) => badge(field(row, 'status')) },
    {
      key: 'last_success_at',
      title: '最近成功',
      render: (row: Row) => time(field(row, 'last_success_at')),
    },
    { key: 'error_code', title: '错误码', render: (row: Row) => text(field(row, 'error_code'), '无') },
    { key: 'freshness', title: '新鲜度', render: (row: Row) => text(field(row, 'freshness')) },
  ];

  async function logout() {
    setLoggingOut(true);
    setLogoutError('');
    try {
      const response = await apiSend('POST', '/auth/logout');
      unwrap(response);
      window.location.hash = '#/overview';
      window.dispatchEvent(new Event('cc:unauthorized'));
    } catch (error) {
      setLogoutError(String(error));
    } finally {
      setLoggingOut(false);
    }
  }

  function saveToken() {
    try {
      window.localStorage.setItem('cc.levelToken', token);
      setToken('');
      setTokenSaved(true);
      setTokenMessage('已保存（本机浏览器）');
    } catch (error) {
      setTokenMessage(`保存失败：${String(error)}`);
    }
  }

  function clearToken() {
    try {
      window.localStorage.removeItem('cc.levelToken');
      setToken('');
      setTokenSaved(false);
      setTokenMessage('已清除');
    } catch (error) {
      setTokenMessage(`清除失败：${String(error)}`);
    }
  }

  return (
    <>
      <PageHead
        title="设置"
        sub="尚未接入真实设置源。查看数据源、能力授权、令牌与会话状态。"
        actions={<Badge tone="warning">示例数据</Badge>}
      />

      <Card>
        <h2>数据源状态</h2>
        {sources.loading ? (
          <StateBox kind="loading" title="正在读取数据源状态" />
        ) : sources.error ? (
          <StateBox kind="error" title="数据源状态不可用" detail={String(sources.error)} onRetry={sources.reload} />
        ) : (
          <DataTable
            columns={sourceColumns}
            rows={sourceRows}
            rowKey={(row: Row) => text(field(row, 'id', 'name'))}
            emptyText="暂无数据源状态"
          />
        )}
      </Card>

      <Card>
        <h2>能力开关状态</h2>
        <p>P0 只读，服务器管理操作未授权；能力开关不能在此开启，须经阶段授权与本机配置流程。</p>
        {capabilities.loading ? (
          <StateBox kind="loading" title="正在读取能力状态" />
        ) : capabilities.error ? (
          <StateBox kind="error" title="能力状态不可用" detail={String(capabilities.error)} onRetry={capabilities.reload} />
        ) : (
          <>
            <p>
              阶段：{text(field(capabilityData, 'phase'))}；整体状态：
              {capabilityData.frozen ? '已冻结' : capabilityData.read_only ? '只读' : '未知'}
            </p>
            {capabilityRows.length ? (
              <ul>
                {capabilityRows.map((item, index) => (
                  <li key={text(field(item, 'id'), `capability-${index}`)}>
                    <strong>{text(field(item, 'name', 'id'))}</strong>{' '}
                    {capabilityBadge(item, capabilityData)}{' '}
                    <span>{text(field(item, 'reason'), '未提供原因')}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p>暂无能力项</p>
            )}
          </>
        )}
      </Card>

      <Card>
        <h2>等级加速令牌</h2>
        <p>只存本机浏览器 localStorage，绝不发送给后端；本地存储不是保险库。</p>
        <label>
          令牌
          <input
            type="password"
            autoComplete="new-password"
            value={token}
            onChange={(event) => setToken(event.target.value)}
          />
        </label>
        <button type="button" onClick={saveToken} disabled={!token}>
          保存
        </button>
        <button type="button" onClick={clearToken}>
          清除
        </button>
        <p aria-live="polite">
          {tokenMessage || (tokenSaved ? '已保存（本机浏览器）' : '尚未保存')}
        </p>
      </Card>

      <Card>
        <h2>认证与会话</h2>
        {auth.loading ? (
          <StateBox kind="loading" title="正在读取会话" />
        ) : auth.error ? (
          <StateBox kind="error" title="会话状态不可用" detail={String(auth.error)} onRetry={auth.reload} />
        ) : (
          <>
            <p>用户名：{text(field(authData, 'username', 'name'))}</p>
            <p>角色：{text(field(authData, 'role', 'roles'))}</p>
            <p>
              TOTP：
              {field(authData, 'totp_enabled') === undefined
                ? '未知'
                : field(authData, 'totp_enabled')
                  ? '已启用'
                  : '未启用'}
            </p>
            <button type="button" onClick={logout} disabled={loggingOut}>
              {loggingOut ? '正在退出…' : '退出登录'}
            </button>
            {logoutError && <p role="alert">退出失败：{logoutError}</p>}
          </>
        )}
      </Card>

      <Card>
        <h2>外观说明</h2>
        <p>白色界面、跟随系统字号，减少动效遵循系统设置。外观设置为只读说明，不提供深色切换。</p>
      </Card>

      {settings.loading ? (
        <small>正在读取设置状态…</small>
      ) : settings.error ? (
        <small role="status">设置状态不可用：{String(settings.error)}</small>
      ) : (
        <small>设置状态：{text(field(settingsData, 'status'), '已读取')}</small>
      )}
    </>
  );
}
