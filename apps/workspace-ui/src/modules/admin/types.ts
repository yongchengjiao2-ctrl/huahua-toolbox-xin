export interface PaymentFieldSpec {
  key: string;
  label: string;
  required?: boolean;
  secret?: boolean;
  placeholder?: string;
  default?: string;
}

export interface PaymentProviderAdmin {
  id: string;
  name: string;
  badge?: string;
  checkoutMode?: string;
  configured: boolean;
  enabled: boolean;
  version: number;
  configDigest?: string;
  updatedBy?: string;
  updatedAt?: string;
  fields: PaymentFieldSpec[];
  maskedValues?: Record<string, string>;
  hasSecrets?: Record<string, boolean>;
}

export interface PaymentProvidersResponse {
  providers: PaymentProviderAdmin[];
  sandboxEnabled: boolean;
  mode: string;
  notifyBaseUrl: string;
}

export interface PaymentNotificationItem {
  id: string;
  providerId: string;
  eventId?: string;
  providerConfigVersion?: number;
  merchantOrderNo?: string;
  orderId?: string;
  providerTradeNo?: string;
  amountFen?: number;
  status: string;
  error?: string;
  processedAt?: string;
  createdAt: string;
}

export interface AdminUserItem {
  id: string;
  username: string;
  displayName?: string;
  role: string;
  status: string;
  tokenVersion: number;
  revokeReason?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface LicensePolicy {
  defaultMachineFreeUses: number;
  enforceSingleMachinePerAccount: boolean;
}

export interface LicenseCodeItem {
  code: string;
  planType: string;
  durationDays?: number;
  grantUses?: number;
  usedUses?: number;
  remainingUses?: number;
  grantPoints?: number;
  grantTier?: string;
  boundMachineId?: string;
  boundUserId?: string;
  activatedAt?: string;
  expiresAt?: string;
  unbindCount?: number;
  maxUnbinds?: number;
  revoked?: boolean;
  revokeReason?: string;
  note?: string;
  createdAt?: string;
}

export interface MachineRecordItem {
  machineId: string;
  freeTotal: number;
  freeUsed: number;
  freeRemaining: number;
  customQuota?: boolean;
  boundLicenseCode?: string;
  boundUserId?: string;
  status: string;
  deviceLabel?: string;
  lastIp?: string;
  osInfo?: string;
  appVersion?: string;
  lastSeenAt?: string;
}

export interface AccountBindingItem {
  userId: string;
  username?: string;
  boundMachineId?: string;
  boundAt?: string;
  unbindCount?: number;
  lastLoginIp?: string;
}

export interface LicensesListResponse {
  ok?: boolean;
  licenses: LicenseCodeItem[];
  machines: MachineRecordItem[];
  accountBindings: AccountBindingItem[];
  policy: LicensePolicy;
}

export interface AccountServerConfig {
  mode: "builtin" | "remote" | "hybrid_fallback" | string;
  serverUrl: string;
  appId: string;
  hasAppSecret: boolean;
  appSecretMasked?: string;
  acceptIncomingSignedRequests: boolean;
  timeoutMs: number;
  envConfigured?: boolean;
  lastSyncOk?: boolean;
  lastSyncAt?: string;
  lastSyncError?: string;
  updatedAt?: string;
}

export interface YingcePluginItem {
  id: string;
  name: string;
  version?: string;
  capabilities?: string[];
  providerIds?: string[];
  sourceKind?: string;
}

export interface YingceProviderDescriptor {
  pluginId: string;
  provider: {
    id: string;
    label: string;
    capabilities?: string[];
    defaultBaseUrl?: string;
  };
}

export interface YingceChannelItem {
  id: string;
  name: string;
  scope: "user" | "system" | string;
  providerId: string;
  baseUrl?: string;
  defaultModel?: string;
  maskedSecrets?: Record<string, string>;
  enabled?: boolean;
}

export interface YingceProbeResult {
  connected: boolean;
  latencyMs?: number;
  httpStatus?: number;
  probeMethod?: string;
  resolvedUrl?: string;
  discoveredModels?: string[];
  diagnostic?: {
    actionableHint?: string;
    upstreamMessage?: string;
    latencyMs?: number;
    httpStatus?: number;
  };
}

export interface BugScreenshotItem {
  fileId: string;
  originalName?: string;
  contentType?: string;
  sizeBytes?: number;
  url: string;
  createdAt?: string;
}

export interface BugReportItem {
  id: string;
  authorId?: string;
  authorUsername?: string;
  authorName?: string;
  groupName?: string;
  title: string;
  module: string;
  severity?: "low" | "normal" | "high" | "critical" | string;
  contactWay?: string;
  clientSurface?: string;
  steps: string;
  diagSummary?: string;
  screenshots?: Array<BugScreenshotItem | string>;
  status: "open" | "in_progress" | "fixed" | "closed" | string;
  statusLabel?: string;
  adminReply?: string;
  repliedBy?: string;
  repliedAt?: string;
  authorUnreadReply?: boolean;
  createdAt: string;
  updatedAt?: string;
}
