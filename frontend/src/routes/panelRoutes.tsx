import { lazy } from 'react';
import type { ComponentType } from 'react';
import { DashboardOutlined, RocketOutlined, SettingOutlined } from '@ant-design/icons';

const IndexPage = lazy(() => import('@/pages/index/IndexPage'));
const TsubasaPage = lazy(() => import('@/pages/tsubasa/TsubasaPage'));
const SettingsPage = lazy(() => import('@/pages/settings/SettingsPage'));

export interface PanelRoute {
  path: string;
  titleKey: string;
  icon: ComponentType;
  component: ComponentType;
}

// Tsubasa-only build: expose dashboard, Tsubasa multi-user panel, and panel settings.
export const PANEL_ROUTES: PanelRoute[] = [
  { path: '/', titleKey: 'menu.dashboard', icon: DashboardOutlined, component: IndexPage },
  { path: '/tsubasa', titleKey: 'menu.inbounds', icon: RocketOutlined, component: TsubasaPage },
  { path: '/settings', titleKey: 'menu.settings', icon: SettingOutlined, component: SettingsPage },
];

export const PANEL_ROUTE_PATHS = PANEL_ROUTES.map((route) => route.path);

export const XRAY_ROUTE_PATHS = new Set<string>();

export const PANEL_TITLE_KEYS: Record<string, string> = Object.fromEntries(
  PANEL_ROUTES.map((route) => [route.path, route.titleKey]),
);
