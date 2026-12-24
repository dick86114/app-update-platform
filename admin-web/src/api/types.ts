export interface ProductProfile {
  schemaVersion?: number;
  product: string;
  name: string;
  tagline: string;
  websiteURL: string;
  releasesURL: string;
  iconURL?: string;
  updatedAt?: string;
}

export interface ReleaseAsset {
  arch: string;
  filename: string;
  url: string;
  sha256: string;
  size: number;
  displayName?: string;
}

export interface Release {
  schemaVersion: number;
  product: string;
  platform: string;
  channel: string;
  version: string;
  versionCode: number;
  publishedAt: string;
  notes: string;
  mandatory: boolean;
  minSupportedVersion: string | null;
  releasePageURL: string;
  assets: ReleaseAsset[];
  isLatest: boolean;
}

export type ProductSource = 'env' | 'registry';

export interface ProductSummary {
  product: string;
  profile: ProductProfile;
  releaseCount: number;
  /** "env" = configured in .env DIST_TOKENS; "registry" = created in admin. */
  source?: ProductSource;
  createdAt?: string;
  updatedAt?: string;
  /** True for registry products whose publish token can be rotated in the admin. */
  canRotateToken?: boolean;
}

export interface CreateProductInput {
  product: string;
  name?: string;
  tagline?: string;
  websiteURL?: string;
  releasesURL?: string;
}

export interface CreateProductResponse {
  product: string;
  /** One-time plaintext publish token; never persisted by the client. */
  token: string;
  profile: ProductProfile;
}

export interface RotateTokenResponse {
  product: string;
  /** One-time plaintext publish token; never persisted by the client. */
  token: string;
}

export interface ProductsResponse {
  products: ProductSummary[];
}

export interface ReleasesResponse {
  product: string;
  profile: ProductProfile;
  releases: Release[];
}

export interface SessionInfo {
  authenticated: boolean;
  expiresAt?: string;
}

export interface ProfileInput {
  name: string;
  tagline: string;
  websiteURL: string;
  releasesURL: string;
}

export interface ProfileResponse {
  profile: ProductProfile;
  landingURL?: string;
}

export interface ReleaseAssetPatch {
  arch: string;
  filename: string;
  displayName?: string;
}

export interface ReleasePatch {
  notes?: string;
  mandatory?: boolean;
  minSupportedVersion?: string;
  releasePageURL?: string;
  assets?: ReleaseAssetPatch[];
}

export interface ReleaseMutationResponse {
  release: Release | null;
  landingURL?: string;
}

export interface RollbackInput {
  platform: string;
  channel: string;
  version: string;
}

export interface PublishInput {
  platform: string;
  channel: string;
  version: string;
  versionCode?: string;
  arch: string;
  file: File;
  notes: string;
  mandatory?: boolean;
  minSupportedVersion?: string;
  releasePageURL?: string;
  displayName?: string;
  allowReplace?: boolean;
}

export interface PublishResponse {
  product?: string;
  platform?: string;
  channel?: string;
  version?: string;
  manifestURL?: string;
  versionManifestURL?: string;
  landingURL?: string;
  assets?: ReleaseAsset[];
  release?: Release;
}

export interface StorageFile {
  filename: string;
  size: number;
}

export interface StorageChannel {
  channel: string;
  isLatest: boolean;
  inHistory: boolean;
}

export interface StorageVersion {
  version: string;
  versionCode: number;
  bytes: number;
  files: StorageFile[];
  channels: StorageChannel[];
  isLatestAnyChannel: boolean;
  deletable: boolean;
  /** Not required by the contract; used when provided for display. */
  publishedAt?: string;
}

export interface StoragePlatform {
  platform: string;
  totalBytes: number;
  versions: StorageVersion[];
}

export interface DiskUsage {
  totalBytes: number;
  freeBytes: number;
}

export interface StorageResponse {
  product: string;
  totalBytes: number;
  filesBytes: number;
  disk?: DiskUsage | null;
  platforms: StoragePlatform[];
}

export interface DeleteReleaseResponse {
  deleted: boolean;
  platform: string;
  version: string;
  freedBytes: number;
}

export interface RetentionSettings {
  keepVersions: number;
  keepDays: number;
  autoCleanup: boolean;
  updatedAt?: string;
}

export interface RetentionInput {
  keepVersions: number;
  keepDays: number;
  autoCleanup: boolean;
}

export interface CleanupCandidate {
  platform: string;
  version: string;
  bytes: number;
  channels?: string[];
  publishedAt?: string;
  reason?: string;
}

export interface CleanupSkipped {
  platform: string;
  version: string;
  reason: string;
}

export interface CleanupResult {
  dryRun: boolean;
  keepVersions?: number;
  keepDays?: number;
  candidates: CleanupCandidate[];
  skipped: CleanupSkipped[];
  deleted: CleanupCandidate[];
  freedBytes: number;
}

export interface SweepCandidate {
  platform?: string;
  version?: string;
  bytes: number;
  /** Optional identifying fields for upload temp leftovers. */
  filename?: string;
  path?: string;
}

export interface SweepResult {
  dryRun: boolean;
  candidates: SweepCandidate[];
  deleted: SweepCandidate[];
  freedBytes: number;
  skipped?: CleanupSkipped[];
}
