import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Badge,
  Button,
  Card,
  Col,
  DatePicker,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Progress,
  QRCode,
  Row,
  Select,
  Space,
  Statistic,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import {
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  LinkOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  PoweroffOutlined,
  ReloadOutlined,
  RedoOutlined,
  SaveOutlined,
  SettingOutlined,
  TeamOutlined,
  FileTextOutlined,
} from '@ant-design/icons';
import dayjs from 'dayjs';

import { httpRequest } from '@/api/http-init';

const { Text, Paragraph } = Typography;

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
  config: TsubasaConfig;
}

interface LogLine {
  n: number;
  text: string;
}

const JSON_HEADERS = { 'Content-Type': 'application/json' };
const GB = 1024 * 1024 * 1024;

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
  const [status, setStatus] = useState<TsubasaStatus | null>(null);
  const [users, setUsers] = useState<TsubasaUser[]>([]);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [loading, setLoading] = useState(false);
  const [actionLoading, setActionLoading] = useState(false);
  const [activeTab, setActiveTab] = useState('users');

  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<TsubasaUser | null>(null);
  const [userForm] = Form.useForm();
  const [configForm] = Form.useForm();

  const [linkModalOpen, setLinkModalOpen] = useState(false);
  const [linkUser, setLinkUser] = useState<TsubasaUser | null>(null);
  const [linkValue, setLinkValue] = useState('');
  const [linkLoading, setLinkLoading] = useState(false);

  const loadAll = useCallback(
    async (silent = false) => {
      if (!silent) setLoading(true);
      try {
        const [st, us] = await Promise.all([
          apiGet<TsubasaStatus>('/panel/api/tsubasa/status'),
          apiGet<TsubasaUser[]>('/panel/api/tsubasa/users'),
        ]);
        setStatus(st);
        setUsers(us || []);
        if (st?.config) {
          configForm.setFieldsValue(st.config);
        }
      } catch (err) {
        if (!silent) {
          message.error(err instanceof Error ? err.message : '加载 Tsubasa 数据失败');
        }
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [configForm],
  );

  const loadLogs = useCallback(async () => {
    try {
      const res = await apiGet<{ last: number; lines: LogLine[] }>(
        '/panel/api/tsubasa/logs?after=0',
      );
      setLogs(res?.lines || []);
    } catch (err) {
      message.warning(err instanceof Error ? err.message : '暂无日志（服务可能未运行）');
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    const poll = async () => {
      try {
        const [st, us] = await Promise.all([
          apiGet<TsubasaStatus>('/panel/api/tsubasa/status'),
          apiGet<TsubasaUser[]>('/panel/api/tsubasa/users'),
        ]);
        if (cancelled) return;
        setStatus(st);
        setUsers(us || []);
        if (st?.config) {
          configForm.setFieldsValue(st.config);
        }
      } catch {
        // Silent background refresh
      }
    };
    void poll();
    const timer = window.setInterval(() => {
      void poll();
    }, 10000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [configForm]);

  const runServiceAction = async (action: 'start' | 'stop' | 'restart', label: string) => {
    setActionLoading(true);
    try {
      await apiPost(`/panel/api/tsubasa/${action}`);
      message.success(`${label}成功`);
      await loadAll(true);
    } catch (err) {
      message.error(err instanceof Error ? err.message : `${label}失败`);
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
        message.success('用户已更新并热重载');
      } else {
        await apiPost('/panel/api/tsubasa/users/add', payload);
        message.success('用户已添加并热重载');
      }
      setUserModalOpen(false);
      await loadAll(true);
    } catch (err) {
      if (err instanceof Error) message.error(err.message);
    }
  };

  const handleToggleUser = async (record: TsubasaUser, checked: boolean) => {
    try {
      await apiPost(`/panel/api/tsubasa/users/update/${record.id}`, {
        ...record,
        enable: checked,
      });
      message.success(checked ? '已启用用户' : '已禁用用户并断开连接');
      await loadAll(true);
    } catch (err) {
      message.error(err instanceof Error ? err.message : '切换状态失败');
    }
  };

  const handleDeleteUser = async (id: number) => {
    try {
      await apiPost(`/panel/api/tsubasa/users/del/${id}`);
      message.success('用户已删除');
      await loadAll(true);
    } catch (err) {
      message.error(err instanceof Error ? err.message : '删除失败');
    }
  };

  const handleResetTraffic = async (id: number) => {
    try {
      await apiPost(`/panel/api/tsubasa/users/reset/${id}`);
      message.success('流量已清零');
      await loadAll(true);
    } catch (err) {
      message.error(err instanceof Error ? err.message : '重置失败');
    }
  };

  const openUserLink = async (record: TsubasaUser) => {
    setLinkUser(record);
    setLinkValue('');
    setLinkModalOpen(true);
    setLinkLoading(true);
    try {
      const host = status?.config?.publicHost || window.location.hostname;
      const res = await apiGet<{ link: string; raw: string }>(
        `/panel/api/tsubasa/users/link/${record.id}?host=${encodeURIComponent(host)}`,
      );
      setLinkValue(res.link || res.raw || '');
    } catch (err) {
      message.error(err instanceof Error ? err.message : '生成链接失败');
    } finally {
      setLinkLoading(false);
    }
  };

  const copyText = async (text: string) => {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
        message.success('已复制到剪贴板');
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
        message.success('已复制到剪贴板');
        return;
      }
    } catch {
      // Fall through to manual copy hint
    }
    message.warning('复制失败，请手动选中复制');
  };

  const handleSaveConfig = async () => {
    try {
      const values = await configForm.validateFields();
      setActionLoading(true);
      await apiPost('/panel/api/tsubasa/config', values);
      message.success('配置已保存并应用');
      await loadAll(true);
    } catch (err) {
      if (err instanceof Error) message.error(err.message);
    } finally {
      setActionLoading(false);
    }
  };

  const columns: ColumnsType<TsubasaUser> = [
    {
      title: '用户名',
      dataIndex: 'name',
      key: 'name',
      render: (name: string, r) => (
        <Space direction="vertical" size={0}>
          <Space size={6}>
            <Text strong>{name}</Text>
            {r.sessions > 0 ? (
              <Badge status="processing" text={<Tag color="green">在线 ({r.sessions})</Tag>} />
            ) : (
              <Tag>离线</Tag>
            )}
          </Space>
          {r.remark && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              {r.remark}
            </Text>
          )}
        </Space>
      ),
    },
    {
      title: '启用',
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
      title: '隧道 IP',
      dataIndex: 'ips',
      key: 'ips',
      render: (ips: string) => <Tag color="blue">{ips}</Tag>,
    },
    {
      title: '流量用量',
      key: 'traffic',
      width: 220,
      render: (_, r) => {
        const used = (r.up || 0) + (r.down || 0);
        const pct = r.total > 0 ? Math.min(100, Math.round((used / r.total) * 100)) : 0;
        return (
          <Space direction="vertical" size={2} style={{ width: '100%' }}>
            <Text style={{ fontSize: 12 }}>
              ↑ {formatBytes(r.up)} / ↓ {formatBytes(r.down)}
            </Text>
            {r.total > 0 ? (
              <Progress
                percent={pct}
                size="small"
                status={pct >= 100 ? 'exception' : 'active'}
                format={() => `${formatBytes(used)} / ${formatBytes(r.total)}`}
              />
            ) : (
              <Text type="secondary" style={{ fontSize: 12 }}>
                总计: {formatBytes(used)} / 不限
              </Text>
            )}
          </Space>
        );
      },
    },
    {
      title: '到期时间',
      dataIndex: 'expiryTime',
      key: 'expiryTime',
      render: (ts: number) => {
        if (!ts) return <Tag color="default">永不过期</Tag>;
        const expired = Date.now() >= ts;
        return <Tag color={expired ? 'red' : 'cyan'}>{dayjs(ts).format('YYYY-MM-DD HH:mm')}</Tag>;
      },
    },
    {
      title: '操作',
      key: 'actions',
      width: 210,
      render: (_, r) => (
        <Space size="small">
          <Tooltip title="Yamabiko 链接 / 二维码">
            <Button
              size="small"
              type="primary"
              ghost
              aria-label={`查看 ${r.name} 链接`}
              icon={<LinkOutlined aria-hidden />}
              onClick={() => void openUserLink(r)}
            />
          </Tooltip>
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

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {status && !status.binaryPath && (
        <Alert
          type="warning"
          showIcon
          message="未检测到 tsubasa-tun 二进制文件"
          description="请将 tsubasa-tun 放置到 bin/tsubasa-tun 或 /usr/local/bin/tsubasa-tun 并赋予执行权限（chmod +x）。"
        />
      )}
      {status?.lastError && (
        <Alert type="error" showIcon message="Tsubasa 运行异常" description={status.lastError} />
      )}

      <Card
        title={
          <Space>
            <span>Tsubasa 服务端状态</span>
            {status?.running ? (
              <Tag color="green">运行中 {status.version ? `v${status.version}` : ''}</Tag>
            ) : (
              <Tag color="red">已停止</Tag>
            )}
          </Space>
        }
        extra={
          <Space wrap>
            <Button
              type="primary"
              icon={<PlayCircleOutlined aria-hidden />}
              loading={actionLoading}
              disabled={status?.running}
              onClick={() => void runServiceAction('start', '启动')}
            >
              启动
            </Button>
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
              disabled={!status?.running}
              onClick={() => void runServiceAction('stop', '停止')}
            >
              停止
            </Button>
          </Space>
        }
      >
        <Row gutter={[16, 16]}>
          <Col xs={12} sm={6}>
            <Statistic
              title="在线用户"
              value={status?.onlineUsers ?? 0}
              suffix={`/ ${status?.activeUsers ?? 0} 启用`}
            />
          </Col>
          <Col xs={12} sm={6}>
            <Statistic title="总用户数" value={status?.totalUsers ?? 0} suffix="/ 64" />
          </Col>
          <Col xs={12} sm={6}>
            <Statistic title="累计上行" value={formatBytes(status?.totalUp ?? 0)} />
          </Col>
          <Col xs={12} sm={6}>
            <Statistic title="累计下行" value={formatBytes(status?.totalDown ?? 0)} />
          </Col>
        </Row>
      </Card>

      <Card>
        <Tabs
          activeKey={activeTab}
          onChange={(key) => {
            setActiveTab(key);
            if (key === 'logs') {
              void loadLogs();
            }
          }}
          items={[
            {
              key: 'users',
              label: (
                <span>
                  <TeamOutlined aria-hidden /> 多用户管理
                </span>
              ),
              children: (
                <Space direction="vertical" size="middle" style={{ width: '100%' }}>
                  <Space style={{ justifyContent: 'space-between', width: '100%' }} wrap>
                    <Button
                      type="primary"
                      icon={<PlusOutlined aria-hidden />}
                      onClick={openAddUser}
                    >
                      添加用户
                    </Button>
                    <Button
                      icon={<ReloadOutlined aria-hidden />}
                      loading={loading}
                      onClick={() => void loadAll(false)}
                    >
                      刷新列表
                    </Button>
                  </Space>
                  <Table
                    rowKey="id"
                    columns={columns}
                    dataSource={users}
                    loading={loading}
                    pagination={{ pageSize: 20 }}
                    scroll={{ x: 760 }}
                  />
                </Space>
              ),
            },
            {
              key: 'config',
              label: (
                <span>
                  <SettingOutlined aria-hidden /> 服务端配置
                </span>
              ),
              children: (
                <Form form={configForm} layout="vertical" style={{ maxWidth: 820 }}>
                  <Row gutter={16}>
                    <Col xs={24} sm={8}>
                      <Form.Item name="enable" label="开机自动启动 Tsubasa" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                      <Form.Item
                        name="listen"
                        label="监听端口 (UDP)"
                        tooltip="例如 :15300 或 :443 或 :15300-15307"
                      >
                        <Input placeholder=":15300" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                      <Form.Item
                        name="tunAddr"
                        label="隧道网段"
                        tooltip="服务端为 .1，用户自动分配 .2 起"
                      >
                        <Input placeholder="10.9.0.1/24" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                      <Form.Item
                        name="publicHost"
                        label="公网 IP / 域名（生成链接用）"
                        tooltip="留空则默认使用当前面板访问地址"
                      >
                        <Input placeholder="例如 8.218.228.41 或 vpn.example.com" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={6}>
                      <Form.Item name="transport" label="传输模式">
                        <Select
                          options={[
                            { value: 'udp', label: '纯 UDP (默认)' },
                            { value: 'auto', label: 'auto (UDP + FakeTCP 自动)' },
                            { value: 'faketcp', label: 'FakeTCP (强制 transport=faketcp)' },
                          ]}
                        />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={6}>
                      <Form.Item name="look" label="流量伪装">
                        <Select
                          options={[
                            { value: '', label: '默认混淆' },
                            { value: 'quic', label: 'QUIC (HTTP/3)' },
                          ]}
                        />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                      <Form.Item name="lookSite" label="伪装回落站点 (可选)">
                        <Input placeholder="www.example.org:443" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                      <Form.Item
                        name="maxRate"
                        label="带宽上限 (可选)"
                        tooltip="例如 100M，留空自动探测"
                      >
                        <Input placeholder="例如 100M" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                      <Form.Item
                        name="connWindow"
                        label="单设备缓存窗口 (小内存推荐 16M~32M)"
                        tooltip="原版默认 64M，小内存机器建议设 16M 或 32M"
                      >
                        <Input placeholder="32M" />
                      </Form.Item>
                    </Col>
                  </Row>

                  <Row gutter={16}>
                    <Col xs={12} sm={4}>
                      <Form.Item name="gateway" label="网关转发" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                    <Col xs={12} sm={4}>
                      <Form.Item name="streams" label="高速流模式" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                    <Col xs={12} sm={4}>
                      <Form.Item name="fec" label="FEC 抗丢包" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                    <Col xs={12} sm={4}>
                      <Form.Item name="multi" label="多设备支持" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                    <Col xs={12} sm={4}>
                      <Form.Item name="firewall" label="自动防火墙" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                    <Col xs={12} sm={4}>
                      <Form.Item name="clientToClient" label="客户端互通" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                    </Col>
                  </Row>

                  <Form.Item name="extraToml" label="高级附加配置 (exit.toml 原生片段，可选)">
                    <Input.TextArea rows={4} placeholder="# 例如: tail-repair = false" />
                  </Form.Item>

                  <Button
                    type="primary"
                    icon={<SaveOutlined aria-hidden />}
                    loading={actionLoading}
                    onClick={() => void handleSaveConfig()}
                  >
                    保存配置并重启 Tsubasa
                  </Button>
                </Form>
              ),
            },
            {
              key: 'logs',
              label: (
                <span>
                  <FileTextOutlined aria-hidden /> 运行日志
                </span>
              ),
              children: (
                <Space direction="vertical" style={{ width: '100%' }}>
                  <Button icon={<ReloadOutlined aria-hidden />} onClick={() => void loadLogs()}>
                    刷新日志
                  </Button>
                  <pre
                    style={{
                      background: '#111',
                      color: '#d4d4d4',
                      padding: 12,
                      borderRadius: 6,
                      maxHeight: 420,
                      overflow: 'auto',
                      fontSize: 12,
                    }}
                  >
                    {logs.length > 0
                      ? logs.map((l) => `${l.n}: ${l.text}`).join('\n')
                      : '暂无日志输出'}
                  </pre>
                </Space>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        title={editingUser ? `编辑用户：${editingUser.name}` : '添加 Tsubasa 用户'}
        open={userModalOpen}
        onOk={() => void handleSaveUser()}
        onCancel={() => setUserModalOpen(false)}
        okText="保存并热重载"
        cancelText="取消"
      >
        <Form form={userForm} layout="vertical">
          <Form.Item
            name="name"
            label="用户名（peers.toml 标识）"
            rules={[{ required: true, message: '请输入用户名（字母/数字/下划线/短横线）' }]}
          >
            <Input placeholder="例如 alice 或 phone01" />
          </Form.Item>
          <Form.Item name="remark" label="备注">
            <Input placeholder="例如 小明的手机" />
          </Form.Item>
          <Form.Item name="password" label="连接密钥（留空自动生成随机密钥）">
            <Input.Password placeholder="留空自动生成 48 位随机十六进制密钥" />
          </Form.Item>
          <Form.Item name="ips" label="隧道 IP（留空自动分配，填 none 表示纯代理模式）">
            <Input placeholder="留空自动分配 10.9.0.x" />
          </Form.Item>
          <Row gutter={16}>
            <Col span={12}>
              <Form.Item name="totalGB" label="流量上限 (GB，0 表示不限)">
                <InputNumber min={0} step={10} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="expiryDate" label="到期时间（留空永不过期）">
                <DatePicker showTime style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="enable" label="启用状态" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={`Yamabiko 客户端导入链接 — ${linkUser?.name || ''}`}
        open={linkModalOpen}
        onCancel={() => setLinkModalOpen(false)}
        footer={[
          <Button
            key="copy"
            type="primary"
            icon={<CopyOutlined aria-hidden />}
            disabled={!linkValue}
            onClick={() => void copyText(linkValue)}
          >
            复制链接
          </Button>,
          <Button key="close" onClick={() => setLinkModalOpen(false)}>
            关闭
          </Button>,
        ]}
      >
        {linkLoading ? (
          <Text>正在生成链接...</Text>
        ) : linkValue ? (
          <Space direction="vertical" align="center" style={{ width: '100%' }} size="middle">
            <QRCode value={linkValue} size={220} />
            <Paragraph
              copyable
              style={{
                width: '100%',
                wordBreak: 'break-all',
                background: 'rgba(128,128,128,0.1)',
                padding: 10,
                borderRadius: 6,
                marginBottom: 0,
              }}
            >
              {linkValue}
            </Paragraph>
          </Space>
        ) : (
          <Alert
            type="warning"
            message="未能生成链接，请确认服务器已放置 tsubasa-tun 且填写了公网 IP/域名。"
          />
        )}
      </Modal>
    </Space>
  );
}
