import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Alert,
  Button,
  ConfigProvider,
  DatePicker,
  Empty,
  Form,
  Input,
  InputNumber,
  Layout,
  Modal,
  Popconfirm,
  Progress,
  QRCode,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  CheckCircleOutlined,
  CloudServerOutlined,
  CodeOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  PoweroffOutlined,
  QrcodeOutlined,
  RedoOutlined,
  ReloadOutlined,
  RocketOutlined,
  SaveOutlined,
  SearchOutlined,
  SettingOutlined,
  TeamOutlined,
  ThunderboltOutlined,
  WifiOutlined,
} from '@ant-design/icons';
import dayjs from 'dayjs';

import { httpRequest } from '@/api/http-init';
import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import './TsubasaPage.css';

const { Text } = Typography;

interface ApiEnvelope<T> {
  success: boolean;
  msg: string;
  obj: T;
}

interface TsubasaConfig {
  id?: number;
  enable: boolean;
  listen: string;
  tunAddr: string;
  gateway: boolean;
  streams: boolean;
  fec: boolean;
  multi: boolean;
  transport: string;
  look: string;
  lookSite: string;
  obfsPrefix: string;
  maxRate: string;
  connWindow: string;
  idle: string;
  clientToClient: boolean;
  firewall: boolean;
  publicHost: string;
  extraToml: string;
}

interface TsubasaUser {
  id: number;
  name: string;
  password: string;
  ips: string;
  remark: string;
  enable: boolean;
  up: number;
  down: number;
  total: number;
  expiryTime: number;
  sessions: number;
  flows: number;
  since?: string;
}

interface TsubasaStatus {
  running: boolean;
  binaryPath: string;
  version: string;
  began: string;
  lastError: string;
  onlineUsers: number;
  totalUsers: number;
  activeUsers: number;
  totalUp: number;
  totalDown: number;
  detectedHost?: string;
  config: TsubasaConfig;
}

interface LogLine {
  n: number;
  text: string;
}

const JSON_HEADERS = { 'Content-Type': 'application/json' };
const GB = 1024 * 1024 * 1024;
const AVATAR_GRADIENTS = [
  'linear-gradient(135deg, #0ea5e9, #2563eb)',
  'linear-gradient(135deg, #10b981, #059669)',
  'linear-gradient(135deg, #8b5cf6, #6d28d9)',
  'linear-gradient(135deg, #f59e0b, #d97706)',
  'linear-gradient(135deg, #ec4899, #db2777)',
  'linear-gradient(135deg, #06b6d4, #0284c7)',
];

function avatarBg(name: string): string {
  let hash = 0;
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) | 0;
  }
  return AVATAR_GRADIENTS[Math.abs(hash) % AVATAR_GRADIENTS.length];
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`;
}

function transportLabel(t?: string): string {
  if (t === 'faketcp') return 'FakeTCP';
  if (t === 'auto') return 'UDP + FakeTCP';
  return 'UDP';
}

async function apiGet<T>(path: string): Promise<T> {
  const res = await httpRequest('GET', path);
  const env = res.data as ApiEnvelope<T>;
  if (!env?.success) {
    throw new Error(env?.msg || '请求失败');
  }
  return env.obj;
}

async function apiPost<T>(path: string, body?: unknown): Promise<T> {
  const res = await httpRequest('POST', path, body, { headers: JSON_HEADERS });
  const env = res.data as ApiEnvelope<T>;
  if (!env?.success) {
    throw new Error(env?.msg || '操作失败');
  }
  return env.obj;
}

export default function TsubasaPage() {
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [messageApi, messageContextHolder] = message.useMessage();
  const configLoadedRef = useRef(false);

  const [status, setStatus] = useState<TsubasaStatus | null>(null);
  const [users, setUsers] = useState<TsubasaUser[]>([]);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [loading, setLoading] = useState(false);
  const [actionLoading, setActionLoading] = useState(false);
  const [activeTab, setActiveTab] = useState<string>('users');
  const [searchText, setSearchText] = useState('');
  const [filterMode, setFilterMode] = useState<'all' | 'online' | 'enabled' | 'disabled'>('all');
  const [logFilter, setLogFilter] = useState('');

  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<TsubasaUser | null>(null);
  const [userForm] = Form.useForm();
  const [configForm] = Form.useForm();

  const [linkModalOpen, setLinkModalOpen] = useState(false);
  const [linkUser, setLinkUser] = useState<TsubasaUser | null>(null);
  const [linkValue, setLinkValue] = useState('');
  const [linkLoading, setLinkLoading] = useState(false);

  const pageClass = ['tsubasa-page', isDark ? 'is-dark' : '', isDark && isUltra ? 'is-ultra' : '']
    .filter(Boolean)
    .join(' ');

  const autoHost =
    status?.detectedHost || (typeof window !== 'undefined' ? window.location.hostname : '');

  const loadAll = useCallback(
    async (silent = false, forceConfig = false) => {
      if (!silent) setLoading(true);
      try {
        const [st, us] = await Promise.all([
          apiGet<TsubasaStatus>('/panel/api/tsubasa/status'),
          apiGet<TsubasaUser[]>('/panel/api/tsubasa/users'),
        ]);
        setStatus(st);
        setUsers(us || []);
        if (st?.config && (forceConfig || !configLoadedRef.current)) {
          configForm.setFieldsValue({
            ...st.config,
            publicHost: st.config.publicHost || st.detectedHost || window.location.hostname,
          });
          configLoadedRef.current = true;
        }
      } catch (err) {
        if (!silent) {
          messageApi.error(err instanceof Error ? err.message : '加载 Tsubasa 数据失败');
        }
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [configForm, messageApi],
  );

  const loadLogs = useCallback(async () => {
    try {
      const res = await apiGet<{ last: number; lines: LogLine[] }>(
        '/panel/api/tsubasa/logs?after=0',
      );
      setLogs(res?.lines || []);
    } catch (err) {
      messageApi.warning(err instanceof Error ? err.message : '暂无日志（服务可能未运行）');
    }
  }, [messageApi]);

  useEffect(() => {
    let cancelled = false;
    async function poll() {
      try {
        const [st, us] = await Promise.all([
          apiGet<TsubasaStatus>('/panel/api/tsubasa/status'),
          apiGet<TsubasaUser[]>('/panel/api/tsubasa/users'),
        ]);
        if (cancelled) return;
        setStatus(st);
        setUsers(us || []);
        if (st?.config && !configLoadedRef.current) {
          configForm.setFieldsValue({
            ...st.config,
            publicHost: st.config.publicHost || st.detectedHost || window.location.hostname,
          });
          configLoadedRef.current = true;
        }
      } catch {
        // Silent background refresh
      }
    }
    void poll();
    const timer = window.setInterval(() => {
      void poll();
    }, 10000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [configForm]);

  const copyText = async (text: string, label = '已复制到剪贴板') => {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
        messageApi.success(label);
        return;
      }
    } catch {
      // Fallback below for plain HTTP contexts
    }
    try {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.focus();
      ta.select();
      const ok = document.execCommand('copy');
      document.body.removeChild(ta);
      if (ok) {
        messageApi.success(label);
        return;
      }
    } catch {
      // Fall through to manual copy hint
    }
    messageApi.warning('复制失败，请手动选中复制');
  };

  const runServiceAction = async (action: 'start' | 'stop' | 'restart', label: string) => {
    setActionLoading(true);
    try {
      await apiPost(`/panel/api/tsubasa/${action}`);
      messageApi.success(`${label}成功`);
      await loadAll(true);
    } catch (err) {
      messageApi.error(err instanceof Error ? err.message : `${label}失败`);
    } finally {
      setActionLoading(false);
    }
  };

  const openAddUser = () => {
    setEditingUser(null);
    userForm.resetFields();
    userForm.setFieldsValue({ enable: true, totalGB: 0, ips: '' });
    setUserModalOpen(true);
  };

  const openEditUser = (record: TsubasaUser) => {
    setEditingUser(record);
    userForm.setFieldsValue({
      name: record.name,
      password: record.password,
      ips: record.ips,
      remark: record.remark,
      enable: record.enable,
      totalGB: record.total > 0 ? Number((record.total / GB).toFixed(2)) : 0,
      expiryDate: record.expiryTime > 0 ? dayjs(record.expiryTime) : null,
    });
    setUserModalOpen(true);
  };

  const handleSaveUser = async () => {
    try {
      const values = await userForm.validateFields();
      const payload = {
        name: values.name,
        password: values.password || '',
        ips: values.ips || '',
        remark: values.remark || '',
        enable: Boolean(values.enable),
        total: values.totalGB > 0 ? Math.round(values.totalGB * GB) : 0,
        expiryTime: values.expiryDate ? values.expiryDate.valueOf() : 0,
      };
      if (editingUser) {
        await apiPost(`/panel/api/tsubasa/users/update/${editingUser.id}`, payload);
        messageApi.success('用户已更新并热重载');
      } else {
        await apiPost('/panel/api/tsubasa/users/add', payload);
        messageApi.success('用户已添加并热重载');
      }
      setUserModalOpen(false);
      await loadAll(true);
    } catch (err) {
      if (err instanceof Error) messageApi.error(err.message);
    }
  };

  const handleToggleUser = async (record: TsubasaUser, checked: boolean) => {
    try {
      await apiPost(`/panel/api/tsubasa/users/update/${record.id}`, {
        ...record,
        enable: checked,
      });
      messageApi.success(checked ? '已启用用户' : '已禁用用户并断开连接');
      await loadAll(true);
    } catch (err) {
      messageApi.error(err instanceof Error ? err.message : '切换状态失败');
    }
  };

  const handleDeleteUser = async (id: number) => {
    try {
      await apiPost(`/panel/api/tsubasa/users/del/${id}`);
      messageApi.success('用户已删除');
      await loadAll(true);
    } catch (err) {
      messageApi.error(err instanceof Error ? err.message : '删除失败');
    }
  };

  const handleResetTraffic = async (id: number) => {
    try {
      await apiPost(`/panel/api/tsubasa/users/reset/${id}`);
      messageApi.success('流量已清零');
      await loadAll(true);
    } catch (err) {
      messageApi.error(err instanceof Error ? err.message : '重置失败');
    }
  };

  const openUserLink = async (record: TsubasaUser) => {
    setLinkUser(record);
    setLinkValue('');
    setLinkModalOpen(true);
    setLinkLoading(true);
    try {
      const host = status?.config?.publicHost || autoHost;
      const res = await apiGet<{ link: string; raw: string }>(
        `/panel/api/tsubasa/users/link/${record.id}?host=${encodeURIComponent(host)}`,
      );
      setLinkValue(res.link || res.raw || '');
    } catch (err) {
      messageApi.error(err instanceof Error ? err.message : '生成链接失败');
    } finally {
      setLinkLoading(false);
    }
  };

  const handleSaveConfig = async () => {
    try {
      const values = await configForm.validateFields();
      setActionLoading(true);
      await apiPost('/panel/api/tsubasa/config', { ...values, multi: true });
      messageApi.success('配置已保存并重启生效');
      await loadAll(true, true);
    } catch (err) {
      if (err instanceof Error) messageApi.error(err.message);
    } finally {
      setActionLoading(false);
    }
  };

  const filteredUsers = useMemo(() => {
    const q = searchText.trim().toLowerCase();
    return users.filter((u) => {
      if (filterMode === 'online' && !(u.sessions > 0)) return false;
      if (filterMode === 'enabled' && !u.enable) return false;
      if (filterMode === 'disabled' && u.enable) return false;
      if (!q) return true;
      return (
        u.name.toLowerCase().includes(q) ||
        (u.remark || '').toLowerCase().includes(q) ||
        (u.ips || '').toLowerCase().includes(q)
      );
    });
  }, [users, searchText, filterMode]);

  const filteredLogs = useMemo(() => {
    const q = logFilter.trim().toLowerCase();
    if (!q) return logs;
    return logs.filter((l) => l.text.toLowerCase().includes(q));
  }, [logs, logFilter]);

  const columns: ColumnsType<TsubasaUser> = [
    {
      title: '用户',
      dataIndex: 'name',
      key: 'name',
      render: (name: string, r) => (
        <div className="tb-user-cell">
          <div className="tb-avatar" style={{ background: avatarBg(name) }}>
            {name.slice(0, 2)}
          </div>
          <div>
            <Space size={8} wrap>
              <Text strong style={{ fontSize: 14 }}>
                {name}
              </Text>
              {r.sessions > 0 ? (
                <span className="tb-online-badge">
                  <span className="tb-online-dot" />
                  在线 · {r.sessions} 会话{r.flows > 0 ? ` / ${r.flows} 连接` : ''}
                </span>
              ) : (
                <Tag bordered={false} style={{ marginInlineEnd: 0, fontSize: 11.5 }}>
                  离线
                </Tag>
              )}
            </Space>
            {r.remark && (
              <div style={{ fontSize: 12, color: 'var(--ant-color-text-tertiary)', marginTop: 2 }}>
                {r.remark}
              </div>
            )}
          </div>
        </div>
      ),
    },
    {
      title: '隧道 IP',
      dataIndex: 'ips',
      key: 'ips',
      width: 140,
      render: (ips: string) => <span className="tb-ip-code">{ips}</span>,
    },
    {
      title: '状态',
      dataIndex: 'enable',
      key: 'enable',
      width: 80,
      render: (enable: boolean, r) => (
        <Switch
          size="small"
          aria-label={`启用 ${r.name}`}
          checked={enable}
          onChange={(v) => void handleToggleUser(r, v)}
        />
      ),
    },
    {
      title: '流量统计',
      key: 'traffic',
      width: 240,
      render: (_, r) => {
        const used = (r.up || 0) + (r.down || 0);
        const pct = r.total > 0 ? Math.min(100, Math.round((used / r.total) * 100)) : 0;
        return (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <div className="tb-traffic-nums">
              <span style={{ color: '#9333ea' }}>↑ {formatBytes(r.up)}</span>
              <span style={{ color: '#0891b2' }}>↓ {formatBytes(r.down)}</span>
            </div>
            {r.total > 0 ? (
              <Progress
                percent={pct}
                size="small"
                strokeColor={pct >= 90 ? '#ef4444' : { '0%': '#008771', '100%': '#1677ff' }}
                format={() => `${formatBytes(used)} / ${formatBytes(r.total)}`}
              />
            ) : (
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                合计 {formatBytes(used)} · 不限流量
              </Text>
            )}
          </div>
        );
      },
    },
    {
      title: '有效期',
      dataIndex: 'expiryTime',
      key: 'expiryTime',
      width: 150,
      render: (ts: number) => {
        if (!ts) {
          return (
            <Tag bordered={false} color="default">
              永不过期
            </Tag>
          );
        }
        const expired = Date.now() >= ts;
        return (
          <Tag bordered={false} color={expired ? 'error' : 'processing'}>
            {expired ? '已过期 · ' : ''}
            {dayjs(ts).format('YYYY-MM-DD HH:mm')}
          </Tag>
        );
      },
    },
    {
      title: '操作',
      key: 'actions',
      width: 240,
      render: (_, r) => (
        <Space size={6}>
          <Button
            size="small"
            type="primary"
            ghost
            icon={<QrcodeOutlined aria-hidden />}
            onClick={() => void openUserLink(r)}
          >
            链接
          </Button>
          <Tooltip title="编辑用户">
            <Button
              size="small"
              aria-label={`编辑 ${r.name}`}
              icon={<EditOutlined aria-hidden />}
              onClick={() => openEditUser(r)}
            />
          </Tooltip>
          <Popconfirm
            title="确认清零该用户的流量统计？"
            onConfirm={() => void handleResetTraffic(r.id)}
          >
            <Tooltip title="重置流量">
              <Button
                size="small"
                aria-label={`重置 ${r.name} 流量`}
                icon={<RedoOutlined aria-hidden />}
              />
            </Tooltip>
          </Popconfirm>
          <Popconfirm
            title={`确认删除用户 ${r.name}？`}
            onConfirm={() => void handleDeleteUser(r.id)}
          >
            <Tooltip title="删除用户">
              <Button
                size="small"
                danger
                aria-label={`删除 ${r.name}`}
                icon={<DeleteOutlined aria-hidden />}
              />
            </Tooltip>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const userQuotaPct = Math.min(100, Math.round(((status?.totalUsers ?? 0) / 64) * 100));

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <Layout className={pageClass}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content className="content-area">
            <div className="tb-shell">
              {status && !status.binaryPath && (
                <Alert
                  type="warning"
                  showIcon
                  banner
                  style={{ borderRadius: 12 }}
                  message="未检测到 tsubasa-tun 二进制文件"
                  description="请将 tsubasa-tun 放置到 /usr/local/x-ui/bin/tsubasa-tun 或 /usr/local/bin/tsubasa-tun 并赋予执行权限。"
                />
              )}
              {status?.lastError && (
                <Alert
                  type="error"
                  showIcon
                  style={{ borderRadius: 12 }}
                  message="Tsubasa 服务提示"
                  description={status.lastError}
                />
              )}

              {/* Hero Bar */}
              <div className="tb-hero">
                <div className="tb-hero-left">
                  <div className="tb-brand-icon">
                    <RocketOutlined aria-hidden />
                  </div>
                  <div>
                    <div className="tb-hero-title-row">
                      <h1 className="tb-hero-title">Tsubasa 控制台</h1>
                      <span className="tb-pill" data-running={String(Boolean(status?.running))}>
                        <span className="tb-pulse-dot" />
                        {status?.running ? '运行中' : '已停止'}
                      </span>
                      {status?.version && (
                        <Tag bordered={false} color="cyan" style={{ marginInlineEnd: 0 }}>
                          v{status.version}
                        </Tag>
                      )}
                    </div>
                    <div className="tb-hero-sub">
                      <span className="tb-meta-chip">
                        <CloudServerOutlined aria-hidden />
                        {status?.config?.listen || ':15300'}
                      </span>
                      <span className="tb-meta-chip">
                        <ThunderboltOutlined aria-hidden />
                        {transportLabel(status?.config?.transport)}
                      </span>
                      <span className="tb-meta-chip">
                        {status?.config?.tunAddr || '10.9.0.1/24'}
                      </span>
                      {(status?.config?.publicHost || autoHost) && (
                        <span>出口: {status?.config?.publicHost || autoHost}</span>
                      )}
                    </div>
                  </div>
                </div>

                <Space wrap size={8}>
                  <Button type="primary" icon={<PlusOutlined aria-hidden />} onClick={openAddUser}>
                    添加用户
                  </Button>
                  {status?.running ? (
                    <>
                      <Button
                        icon={<ReloadOutlined aria-hidden />}
                        loading={actionLoading}
                        onClick={() => void runServiceAction('restart', '重启')}
                      >
                        重启
                      </Button>
                      <Button
                        danger
                        icon={<PoweroffOutlined aria-hidden />}
                        loading={actionLoading}
                        onClick={() => void runServiceAction('stop', '停止')}
                      >
                        停止
                      </Button>
                    </>
                  ) : (
                    <Button
                      icon={<PlayCircleOutlined aria-hidden />}
                      loading={actionLoading}
                      onClick={() => void runServiceAction('start', '启动')}
                    >
                      启动服务
                    </Button>
                  )}
                </Space>
              </div>

              {/* KPI Grid */}
              <div className="tb-kpi-grid">
                <div className="tb-kpi-card">
                  <div className="tb-kpi-top">
                    <span className="tb-kpi-label">当前在线</span>
                    <div className="tb-kpi-icon" data-tone="green">
                      <WifiOutlined aria-hidden />
                    </div>
                  </div>
                  <div className="tb-kpi-value">{status?.onlineUsers ?? 0}</div>
                  <div className="tb-kpi-foot">已启用 {status?.activeUsers ?? 0} 位用户</div>
                </div>

                <div className="tb-kpi-card">
                  <div className="tb-kpi-top">
                    <span className="tb-kpi-label">用户容量</span>
                    <div className="tb-kpi-icon" data-tone="blue">
                      <TeamOutlined aria-hidden />
                    </div>
                  </div>
                  <div className="tb-kpi-value">
                    {status?.totalUsers ?? 0}
                    <span style={{ fontSize: 15, fontWeight: 500, color: 'var(--tb-faint)' }}>
                      {' '}
                      / 64
                    </span>
                  </div>
                  <Progress
                    percent={userQuotaPct}
                    showInfo={false}
                    size="small"
                    strokeColor="#2563eb"
                    style={{ marginTop: 6, marginBottom: 0 }}
                  />
                </div>

                <div className="tb-kpi-card">
                  <div className="tb-kpi-top">
                    <span className="tb-kpi-label">累计上行</span>
                    <div className="tb-kpi-icon" data-tone="purple">
                      <ArrowUpOutlined aria-hidden />
                    </div>
                  </div>
                  <div className="tb-kpi-value">{formatBytes(status?.totalUp ?? 0)}</div>
                  <div className="tb-kpi-foot">客户端上传总计</div>
                </div>

                <div className="tb-kpi-card">
                  <div className="tb-kpi-top">
                    <span className="tb-kpi-label">累计下行</span>
                    <div className="tb-kpi-icon" data-tone="cyan">
                      <ArrowDownOutlined aria-hidden />
                    </div>
                  </div>
                  <div className="tb-kpi-value">{formatBytes(status?.totalDown ?? 0)}</div>
                  <div className="tb-kpi-foot">客户端下载总计</div>
                </div>
              </div>

              {/* Main Workspace Card */}
              <div className="tb-main-card">
                <div className="tb-main-header">
                  <Segmented
                    size="large"
                    value={activeTab}
                    onChange={(val) => {
                      const next = String(val);
                      setActiveTab(next);
                      if (next === 'logs') {
                        void loadLogs();
                      }
                    }}
                    options={[
                      {
                        value: 'users',
                        label: (
                          <Space size={6}>
                            <TeamOutlined aria-hidden />
                            <span>多用户管理 ({users.length})</span>
                          </Space>
                        ),
                      },
                      {
                        value: 'config',
                        label: (
                          <Space size={6}>
                            <SettingOutlined aria-hidden />
                            <span>服务端配置</span>
                          </Space>
                        ),
                      },
                      {
                        value: 'logs',
                        label: (
                          <Space size={6}>
                            <CodeOutlined aria-hidden />
                            <span>运行日志</span>
                          </Space>
                        ),
                      },
                    ]}
                  />

                  {activeTab === 'users' && (
                    <Space wrap size={8}>
                      <Input
                        allowClear
                        aria-label="搜索用户名、备注或 IP"
                        prefix={<SearchOutlined aria-hidden />}
                        placeholder="搜索用户名 / 备注 / IP"
                        value={searchText}
                        onChange={(e) => setSearchText(e.target.value)}
                        style={{ width: 210 }}
                      />
                      <Select
                        aria-label="筛选用户状态"
                        value={filterMode}
                        onChange={setFilterMode}
                        style={{ width: 110 }}
                        options={[
                          { value: 'all', label: '全部状态' },
                          { value: 'online', label: '仅在线' },
                          { value: 'enabled', label: '已启用' },
                          { value: 'disabled', label: '已禁用' },
                        ]}
                      />
                      <Tooltip title="刷新数据">
                        <Button
                          aria-label="刷新用户列表"
                          icon={<ReloadOutlined aria-hidden />}
                          loading={loading}
                          onClick={() => void loadAll(false)}
                        />
                      </Tooltip>
                    </Space>
                  )}

                  {activeTab === 'logs' && (
                    <Space wrap size={8}>
                      <Input
                        allowClear
                        aria-label="过滤日志关键字"
                        prefix={<SearchOutlined aria-hidden />}
                        placeholder="过滤日志关键字"
                        value={logFilter}
                        onChange={(e) => setLogFilter(e.target.value)}
                        style={{ width: 200 }}
                      />
                      <Button
                        icon={<CopyOutlined aria-hidden />}
                        onClick={() =>
                          void copyText(
                            filteredLogs.map((l) => `${l.n}: ${l.text}`).join('\n'),
                            '日志已复制',
                          )
                        }
                      >
                        复制
                      </Button>
                      <Button icon={<ReloadOutlined aria-hidden />} onClick={() => void loadLogs()}>
                        刷新日志
                      </Button>
                    </Space>
                  )}
                </div>

                <div className="tb-main-body">
                  {activeTab === 'users' && (
                    <Table
                      rowKey="id"
                      columns={columns}
                      dataSource={filteredUsers}
                      loading={loading}
                      pagination={{ pageSize: 15, showSizeChanger: false }}
                      scroll={{ x: 860 }}
                      locale={{
                        emptyText: (
                          <Empty description="暂无用户，点击右上角「添加用户」创建第一个账号">
                            <Button
                              type="primary"
                              icon={<PlusOutlined aria-hidden />}
                              onClick={openAddUser}
                            >
                              立即添加用户
                            </Button>
                          </Empty>
                        ),
                      }}
                    />
                  )}

                  {activeTab === 'config' && (
                    <Form form={configForm} layout="vertical">
                      <div className="tb-config-grid">
                        <div className="tb-section-box">
                          <h3 className="tb-section-title">
                            <CloudServerOutlined aria-hidden /> 基础网络与监听
                          </h3>
                          <Form.Item
                            name="listen"
                            label="监听端口"
                            tooltip="例如 :25001、:15300 或多端口 :15300-15307"
                          >
                            <Input placeholder=":25001" />
                          </Form.Item>
                          <Form.Item
                            label="公网 IP / 域名（生成链接用）"
                            tooltip="自动识别当前访问的服务器 IP / 域名（适用于 NAT 与 SSH 登录 IP），留空也可自动使用"
                          >
                            <Space.Compact style={{ width: '100%' }}>
                              <Form.Item name="publicHost" noStyle>
                                <Input
                                  aria-label="公网 IP 或域名"
                                  placeholder={
                                    autoHost
                                      ? `自动识别: ${autoHost}`
                                      : '留空自动识别当前服务器 IP / 域名'
                                  }
                                />
                              </Form.Item>
                              <Button
                                disabled={!autoHost}
                                onClick={() => configForm.setFieldValue('publicHost', autoHost)}
                              >
                                自动识别
                              </Button>
                            </Space.Compact>
                          </Form.Item>
                          <Form.Item
                            name="tunAddr"
                            label="隧道内网网段"
                            tooltip="服务端占 .1，用户自动分配 .2 ~ .254"
                          >
                            <Input placeholder="10.9.0.1/24" />
                          </Form.Item>
                          <Form.Item name="transport" label="传输模式">
                            <Select
                              options={[
                                { value: 'udp', label: '纯 UDP (默认，最高性能)' },
                                { value: 'auto', label: 'auto (UDP + FakeTCP 自动选择)' },
                                {
                                  value: 'faketcp',
                                  label: 'FakeTCP (强制链接输出 transport=faketcp)',
                                },
                              ]}
                            />
                          </Form.Item>
                        </div>

                        <div className="tb-section-box">
                          <h3 className="tb-section-title">
                            <ThunderboltOutlined aria-hidden /> 伪装与小内存调优
                          </h3>
                          <Form.Item name="look" label="流量伪装模式">
                            <Select
                              options={[
                                { value: '', label: '默认随机混淆' },
                                { value: 'quic', label: 'QUIC (模拟浏览器 HTTP/3)' },
                              ]}
                            />
                          </Form.Item>
                          <Form.Item name="lookSite" label="伪装回落站点（可选）">
                            <Input placeholder="www.example.org:443" />
                          </Form.Item>
                          <Form.Item
                            name="connWindow"
                            label="单设备缓存窗口（小内存推荐 16M~32M）"
                            tooltip="原版默认 64M，小内存机器调低可防止 OOM"
                          >
                            <Input placeholder="32M" />
                          </Form.Item>
                          <Form.Item
                            name="maxRate"
                            label="全局带宽上限（可选）"
                            tooltip="例如 100M，留空自动探测"
                          >
                            <Input placeholder="留空自动探测" />
                          </Form.Item>
                          <Form.Item
                            name="idle"
                            label="空闲超时 (idle)"
                            tooltip="设备无流量多久后判定离线并释放会话（默认 2m，跨境建议 5m）"
                          >
                            <Input placeholder="5m" />
                          </Form.Item>
                        </div>
                      </div>

                      <div className="tb-section-box" style={{ marginTop: 18 }}>
                        <h3 className="tb-section-title">
                          <CheckCircleOutlined aria-hidden /> 核心特性开关
                        </h3>
                        <div className="tb-switch-grid">
                          <div className="tb-switch-card">
                            <div>
                              <div className="tb-switch-meta-title">开机自启服务</div>
                              <div className="tb-switch-meta-desc">随 x-ui 面板自动拉起</div>
                            </div>
                            <Form.Item name="enable" valuePropName="checked">
                              <Switch aria-label="开机自启服务" />
                            </Form.Item>
                          </div>

                          <div className="tb-switch-card">
                            <div>
                              <div className="tb-switch-meta-title">网关转发 (Gateway)</div>
                              <div className="tb-switch-meta-desc">自动 NAT 允许客户端上网</div>
                            </div>
                            <Form.Item name="gateway" valuePropName="checked">
                              <Switch aria-label="网关转发" />
                            </Form.Item>
                          </div>

                          <div className="tb-switch-card">
                            <div>
                              <div className="tb-switch-meta-title">高速流模式 (Streams)</div>
                              <div className="tb-switch-meta-desc">弱网下保持高下载速度</div>
                            </div>
                            <Form.Item name="streams" valuePropName="checked">
                              <Switch aria-label="高速流模式" />
                            </Form.Item>
                          </div>

                          <div className="tb-switch-card">
                            <div>
                              <div className="tb-switch-meta-title">FEC 抗丢包</div>
                              <div className="tb-switch-meta-desc">前向纠错自动还原丢包</div>
                            </div>
                            <Form.Item name="fec" valuePropName="checked">
                              <Switch aria-label="FEC 抗丢包" />
                            </Form.Item>
                          </div>

                          <div className="tb-switch-card">
                            <div>
                              <div className="tb-switch-meta-title">自动防火墙</div>
                              <div className="tb-switch-meta-desc">自动管理 nftables 放行规则</div>
                            </div>
                            <Form.Item name="firewall" valuePropName="checked">
                              <Switch aria-label="自动防火墙" />
                            </Form.Item>
                          </div>

                          <div className="tb-switch-card">
                            <div>
                              <div className="tb-switch-meta-title">客户端互通</div>
                              <div className="tb-switch-meta-desc">多用户场景建议保持关闭</div>
                            </div>
                            <Form.Item name="clientToClient" valuePropName="checked">
                              <Switch aria-label="客户端互通" />
                            </Form.Item>
                          </div>
                        </div>
                      </div>

                      <div className="tb-section-box" style={{ marginTop: 18 }}>
                        <h3 className="tb-section-title">
                          <CodeOutlined aria-hidden /> 高级附加配置（exit.toml 原生片段，可选）
                        </h3>
                        <Form.Item name="extraToml" style={{ marginBottom: 0 }}>
                          <Input.TextArea
                            aria-label="高级附加配置 exit.toml"
                            rows={3}
                            placeholder="# 例如: tail-repair = false"
                            style={{ fontFamily: 'ui-monospace, monospace' }}
                          />
                        </Form.Item>
                      </div>

                      <div style={{ marginTop: 18, display: 'flex', justifyContent: 'flex-end' }}>
                        <Button
                          type="primary"
                          size="large"
                          icon={<SaveOutlined aria-hidden />}
                          loading={actionLoading}
                          onClick={() => void handleSaveConfig()}
                        >
                          保存配置并重启 Tsubasa
                        </Button>
                      </div>
                    </Form>
                  )}

                  {activeTab === 'logs' && (
                    <div className="tb-terminal">
                      <div className="tb-terminal-bar">
                        <div className="tb-terminal-dots">
                          <span style={{ background: '#ff5f56' }} />
                          <span style={{ background: '#ffbd2e' }} />
                          <span style={{ background: '#27c93f' }} />
                          <span className="tb-terminal-title">
                            tsubasa-tun · /v1/logs ({filteredLogs.length} lines)
                          </span>
                        </div>
                      </div>
                      <pre className="tb-terminal-body">
                        {filteredLogs.length > 0
                          ? filteredLogs
                              .map((l) => `${String(l.n).padStart(4, ' ')} │ ${l.text}`)
                              .join('\n')
                          : '暂无日志输出（请确认 Tsubasa 服务正在运行）'}
                      </pre>
                    </div>
                  )}
                </div>
              </div>
            </div>
          </Layout.Content>
        </Layout>
      </Layout>

      {/* Add / Edit User Modal */}
      <Modal
        title={editingUser ? `编辑用户 · ${editingUser.name}` : '添加 Tsubasa 用户'}
        open={userModalOpen}
        onOk={() => void handleSaveUser()}
        onCancel={() => setUserModalOpen(false)}
        okText="保存并热重载"
        cancelText="取消"
        width={520}
      >
        <Form form={userForm} layout="vertical" style={{ marginTop: 12 }}>
          <Form.Item
            name="name"
            label="用户名（peers.toml 唯一标识）"
            rules={[{ required: true, message: '请输入用户名（字母/数字/下划线/短横线）' }]}
          >
            <Input placeholder="例如 alice 或 phone01" />
          </Form.Item>
          <Form.Item name="remark" label="备注说明">
            <Input placeholder="例如 公司电脑 / 家里路由" />
          </Form.Item>
          <Form.Item name="password" label="连接密钥（留空自动生成随机 48 位密钥）">
            <Input.Password placeholder="留空自动生成安全密钥" />
          </Form.Item>
          <Form.Item name="ips" label="隧道内网 IP（留空自动分配，填 none 表示纯代理模式）">
            <Input placeholder="留空自动分配 10.9.0.x" />
          </Form.Item>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
            <Form.Item name="totalGB" label="流量上限 (GB，0 为不限)">
              <InputNumber min={0} step={10} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="expiryDate" label="到期时间（留空永不过期）">
              <DatePicker showTime style={{ width: '100%' }} />
            </Form.Item>
          </div>
          <Form.Item
            name="enable"
            label="启用状态"
            valuePropName="checked"
            style={{ marginBottom: 0 }}
          >
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      {/* Link & QR Modal */}
      <Modal
        title={`Yamabiko 导入链接 · ${linkUser?.name || ''}`}
        open={linkModalOpen}
        onCancel={() => setLinkModalOpen(false)}
        width={500}
        footer={[
          <Button key="close" onClick={() => setLinkModalOpen(false)}>
            关闭
          </Button>,
          <Button
            key="copy"
            type="primary"
            icon={<CopyOutlined aria-hidden />}
            disabled={!linkValue}
            onClick={() => void copyText(linkValue, '导入链接已复制到剪贴板')}
          >
            一键复制链接
          </Button>,
        ]}
      >
        {linkLoading ? (
          <div
            style={{
              padding: '40px 0',
              textAlign: 'center',
              color: 'var(--ant-color-text-secondary)',
            }}
          >
            正在生成链接...
          </div>
        ) : linkValue ? (
          <Space
            direction="vertical"
            align="center"
            style={{ width: '100%', paddingTop: 8 }}
            size={16}
          >
            <div className="tb-qr-wrap">
              <QRCode
                value={linkValue}
                size={210}
                bordered={false}
                color="#111827"
                bgColor="#ffffff"
              />
            </div>
            <Space wrap size={6} style={{ justifyContent: 'center' }}>
              {linkUser?.ips && <Tag color="blue">IP: {linkUser.ips}</Tag>}
              <Tag color="geekblue">{transportLabel(status?.config?.transport)}</Tag>
              {status?.config?.listen && <Tag>{status.config.listen}</Tag>}
            </Space>
            <div className="tb-link-box">{linkValue}</div>
          </Space>
        ) : (
          <Alert type="warning" showIcon message="未能生成链接，请确认服务已配置公网 IP/域名。" />
        )}
      </Modal>
    </ConfigProvider>
  );
}
