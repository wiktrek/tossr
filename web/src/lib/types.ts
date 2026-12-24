// Shapes of the JSON the Go server returns. Only fields the UI reads are listed.

export type ActivityUnit = 'day' | 'month' | 'year';

export type Perm = 'upload' | 'organize' | 'delete' | 'share' | 'share_upload' | 'drops' | 'webhooks' | 'webdav';
export type Perms = Partial<Record<Perm, boolean>>;

export interface User {
  mfa?: 'setup' | 'verify';
  id: string;
  username: string;
  display_name: string;
  email: string;
  is_admin: boolean;
  disabled?: boolean;
  must_change_password?: boolean;
  perms?: Perms;
  role?: string;
  role_id?: string;
  quota: number;
  used: number;
  max_share_days?: number;
  totp_enabled?: boolean;
  recovery_left?: number;
  strip_metadata?: boolean;
  has_password?: boolean;
}

export interface AdminUser extends User {
  last_login_at?: number;
  sessions?: number;
  files: number;
  drops: number;
  shares: number;
}

export interface Status {
  app_name?: string;
  user: User | null;
  setup_needed: boolean;
  signup: boolean;
  base_url: string;
  chunk_size: number;
  parallel_uploads: number;
  version: string;
  activity_keep: number;
  activity_unit: ActivityUnit;
  sso?: SSOButton[];
  password_login?: boolean;
}

export interface SSOButton {
  id: string;
  name: string;
}

export interface SSOProvider extends SSOButton {
  issuer: string;
  client_id: string;
  client_secret?: string; // only sent when changed
  has_secret?: boolean;
  scopes: string;
  auto_create: boolean;
  link_by_email: boolean;
  allowed_domains: string;
}

export interface SSOSettings {
  providers: SSOProvider[];
  disable_password_login: boolean;
}

export interface SSOResponse {
  settings: SSOSettings;
  callback_url: string;
}

export interface Identity {
  id: string;
  provider: string;
  provider_name: string;
  email: string;
  created_at: number;
  last_used_at: number;
}

export interface Folder {
  id: string;
  name: string;
  parent_id: string;
  created_at: number;
  tags?: string[]; // tag ids
}

export interface FileItem {
  id: string;
  name: string;
  size: number;
  mime: string;
  folder_id?: string;
  created_at: number;
  thumb?: boolean;
  drop_id?: string;
  path?: string;
  tags?: string[]; // tag ids
}

export type TagColorName = 'gray' | 'red' | 'orange' | 'yellow' | 'green' | 'teal' | 'blue' | 'purple' | 'pink';
// one of the names, or a custom colour as #rrggbb
export type TagColor = TagColorName | (string & {});

export interface TagInfo {
  id: string;
  name: string;
  color: TagColor;
  files: number;
  folders: number;
  created_at: number;
}

// picks files and folders by tag, from anywhere: every tag in `all`, one or more in `any`, none in `none`
export interface TagRule {
  all: string[];
  any: string[];
  none: string[];
  q: string; // name contains
  kind: '' | 'files' | 'folders';
}

export interface SmartFolder {
  id: string;
  name: string;
  rule: TagRule;
  created_at: number;
}

export interface FolderListing {
  path: { id: string; name: string }[];
  folders: Folder[];
  files: FileItem[];
}

export interface Privacy {
  strip_metadata?: boolean;
  random_names?: boolean;
  hide_ip?: boolean;
}

export type Grant = Record<'view'|'download'|'upload'|'edit'|'delete'|'reshare',boolean>;
export interface Share extends Privacy {
  id: string;
  token: string;
  file_id?: string;
  folder_id?: string;
  target_name: string;
  title: string;
  message: string;
  allow_upload?: boolean;
  recipients?: string[];
  rights?: Record<string, Grant>;
  log_downloads?: boolean;
  has_password?: boolean;
  expires_at?: number;
  viewers?: string[];
  bandwidth: number;
  watermark: string;
  daily?: Record<string, number>;
  downloads: number;
  max_downloads?: number;
}

export interface Drop extends Privacy {
  brand?: string;
  tag_ids?: string[];
  id: string;
  slug: string;
  title: string;
  description: string;
  active: boolean;
  folder_id?: string;
  folder_path?: string[];
  max_file_size?: number;
  max_total_size?: number;
  max_files?: number;
  max_submissions?: number;
  allowed_types?: string;
  expires_at?: number;
  has_password?: boolean;
  require_name: boolean;
  require_email: boolean;
  allow_message: boolean;
  subfolders: boolean;
  webhook_url?: string;
  webhook_format?: string;
  submission_count: number;
  bytes_received: number;
}

export interface Submission {
  decision?: string;
  id: string;
  name?: string;
  email?: string;
  message?: string;
  created_at: number;
  file_count: number;
  total_size: number;
  status: string;
  folder_id?: string;
  files: FileItem[];
}

export interface Session {
  id: string;
  user_agent: string;
  ip?: string;
  created_at: number;
  last_seen_at?: number;
  current?: boolean;
}

export interface AppPassword {
  id: string;
  name: string;
  created_at: number;
  last_used_at?: number;
  last_ip?: string;
}

export interface ActivityEvent {
  id: number;
  at: number;
  kind: string;
  target?: string;
  actor?: string;
  actor_id?: string;
  owner?: string;
  ip?: string;
  detail?: Record<string, any>;
}

export interface Role {
  id: string;
  name: string;
  perms: Perms;
  max_share_days: number;
  users: number;
}

export interface RolesResponse {
  roles: Role[];
  default_role: string;
}

export interface ServerSettings {
  app_name: string;
  signup: boolean;
  base_url: string;
  default_quota: number;
  max_file_size: number;
  chunk_size: number;
  parallel_uploads: number;
  session_days: number;
  require_mfa: boolean;
  idle_minutes: number;
  upload_hours: number;
  parallel_downloads: number;
  ip_allow: string;
  ip_block: string;
  country_allow: string;
  country_block: string;
  activity_keep: number;
  activity_unit: ActivityUnit;
}

export interface StorageInfo {
  path?: string;
  network?: boolean;
  fs?: string;
  total?: number;
  free?: number;
  available?: boolean;
}

export interface AdminUsersResponse {
  users: AdminUser[];
  settings: ServerSettings;
  storage?: StorageInfo;
  total_used: number;
}

export type BackupSchedule = 'off' | 'daily' | 'weekly';

export interface BackupSettings {
  schedule: BackupSchedule;
  hour: number;
  keep: number;
  full: boolean;
}

export interface BackupFile {
  name: string;
  size: number;
  created_at: number;
  full: boolean;
}

export interface BackupResult {
  at: number;
  name?: string;
  size?: number;
  files: number;
  missing?: number;
  full: boolean;
  auto: boolean;
  error?: string;
}

export interface BackupsResponse {
  settings: BackupSettings;
  dir: string;
  backups: BackupFile[];
  running: boolean;
  running_full: boolean;
  progress: { done: number; total: number };
  last?: BackupResult;
  last_ok: number;
  next_at: number;
  estimate_full: number;
  estimate_db: number;
  free?: number;
  key_in_data: boolean;
  key_path: string;
  same_disk: boolean;
}

export interface SecurityCheck {
  level: 'warn' | 'info';
  title: string;
  detail: string;
}

export interface UploadSlot {
  id: string;
  token: string;
}

export interface UpdateInfo {
  current: string;
  latest: string;
  url: string;
  outdated: boolean;
  checked_at: number;
  error?: string;
}
