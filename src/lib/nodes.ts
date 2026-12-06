export type NodeId = 'de' | 'ee' | 'nl' | 'pl';
export type LabelKey = 'germany' | 'estonia' | 'netherlands' | 'poland';

export interface Server {
  value: NodeId;
  flagImg: string;
  labelKey: LabelKey;
  ip: string;
  pingUrl: string;
}

const nodeDefaults: Record<NodeId, { ip: string; url: string }> = {
  de: {
    ip: import.meta.env.VITE_LG_DE_IP || '203.0.113.11',
    url: import.meta.env.VITE_LG_DE_URL || 'https://lg-de.your-domain.com',
  },
  ee: {
    ip: import.meta.env.VITE_LG_EE_IP || '203.0.113.14',
    url: import.meta.env.VITE_LG_EE_URL || 'https://lg-ee.your-domain.com',
  },
  nl: {
    ip: import.meta.env.VITE_LG_NL_IP || '203.0.113.15',
    url: import.meta.env.VITE_LG_NL_URL || 'https://lg-nl.your-domain.com',
  },
  pl: {
    ip: import.meta.env.VITE_LG_PL_IP || '203.0.113.13',
    url: import.meta.env.VITE_LG_PL_URL || 'https://lg-pl.your-domain.com',
  },
};

const configuredNodeIds = import.meta.env.VITE_NODE_IDS?.trim();
const enabledNodeIds = new Set(
  (configuredNodeIds || '')
    .split(',')
    .map((id) => id.trim())
    .filter((id): id is NodeId => ['de', 'ee', 'nl', 'pl'].includes(id))
);

export const servers: Server[] = [
  {
    value: 'de',
    flagImg: 'https://cdn.jsdelivr.net/npm/emoji-datasource-apple/img/apple/64/1f1e9-1f1ea.png',
    labelKey: 'germany',
    ip: nodeDefaults.de.ip,
    pingUrl: `${nodeDefaults.de.url}/health`,
  },
  {
    value: 'ee',
    flagImg: 'https://cdn.jsdelivr.net/npm/emoji-datasource-apple/img/apple/64/1f1ea-1f1ea.png',
    labelKey: 'estonia',
    ip: nodeDefaults.ee.ip,
    pingUrl: `${nodeDefaults.ee.url}/health`,
  },
  {
    value: 'nl',
    flagImg: 'https://cdn.jsdelivr.net/npm/emoji-datasource-apple/img/apple/64/1f1f3-1f1f1.png',
    labelKey: 'netherlands',
    ip: nodeDefaults.nl.ip,
    pingUrl: `${nodeDefaults.nl.url}/health`,
  },
  {
    value: 'pl',
    flagImg: 'https://cdn.jsdelivr.net/npm/emoji-datasource-apple/img/apple/64/1f1f5-1f1f1.png',
    labelKey: 'poland',
    ip: nodeDefaults.pl.ip,
    pingUrl: `${nodeDefaults.pl.url}/health`,
  },
].filter((server) => !configuredNodeIds || enabledNodeIds.has(server.value));

export const iperf3Hosts: Record<NodeId, string> = {
  de: nodeDefaults.de.ip,
  ee: nodeDefaults.ee.ip,
  nl: nodeDefaults.nl.ip,
  pl: nodeDefaults.pl.ip,
};

export const testfileHosts: Record<NodeId, string> = {
  de: nodeDefaults.de.url,
  ee: nodeDefaults.ee.url,
  nl: nodeDefaults.nl.url,
  pl: nodeDefaults.pl.url,
};

export const commands = [
  { value: 'ping', label: 'Ping' },
  { value: 'traceroute', label: 'Traceroute' },
  { value: 'mtr', label: 'MTR' },
] as const;

export type CommandValue = (typeof commands)[number]['value'];
