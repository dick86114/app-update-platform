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

export interface ProductSummary {
  product: string;
  profile: ProductProfile;
  releaseCount: number;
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
