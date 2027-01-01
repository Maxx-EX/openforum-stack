import { api, type PageMeta } from './http'

export interface PublicUser {
  id: number
  public_id: string
  username: string
  nickname: string
  avatar_url: string
  signature: string
  email?: string
  status?: string
  verified_type?: string
  badge_text?: string
  created_at?: string
  permissions?: string[]
  bio?: string
  role?: string
  level?: number
  points?: number
  follower_count?: number
  following_count?: number
  post_count?: number
  badges?: string[]
  is_following?: boolean
  is_self?: boolean
}

export interface Post {
  id: number
  public_id: string
  author_id: number
  category_id: number
  channel_id?: number
  title: string
  summary: string
  excerpt?: string
  collections?: Array<{ id: number; slug: string; title: string; position: number; post_count: number }>
  content_html?: string
  cover_url?: string
  status: string
  pinned?: boolean
  featured?: boolean
  allow_comment?: boolean
  nsfw?: boolean
  like_count: number
  comment_count: number
  view_count: number
  fav_count?: number
  tags?: string
  tag_list?: string[]
  category_slug?: string
  category_name?: string
  published_at?: string | null
  created_at: string
  liked?: boolean
  favorited?: boolean
  can_edit?: boolean
  locked?: boolean
  paywall?: Paywall | null
  author_name?: string
  author_avatar?: string
}

export interface Comment {
  id: number
  post_id: number
  author_id: number
  parent_id: number
  root_id?: number
  content: string
  like_count: number
  status: string
  pinned?: boolean
  created_at: string
  author_name?: string
  author_avatar?: string
  liked?: boolean
  can_delete?: boolean
  replies?: Comment[]
}

export interface Paged<T> {
  items: T[]
  page: PageMeta
}

export interface Category {
  id: number
  slug: string
  name: string
  description: string
  post_count?: number
}

export interface Channel {
  id: number
  slug: string
  name: string
  description: string
  avatar_url?: string
  cover_url?: string
  announcement?: string
  rules?: string
  visibility: string
  price_cents: number
  currency: string
  subscriber_count: number
  category?: string
}

export interface NotificationItem {
  id: number
  type: string
  title: string
  body: string
  target_type?: string
  target_id?: number
  read_at?: string | null
  created_at: string
  actor_name?: string
  actor_id?: number
  url?: string
}

export interface Conversation {
  id: number
  type: string
  title: string
  avatar_url?: string
  member_count?: number
  last_message?: Message
  unread: number
  peer?: PublicUser
}

export interface Message {
  id: number
  conversation_id: number
  sender_id: number
  type: string
  body: string
  created_at: string
  sender_name?: string
  sender_avatar?: string
  mine?: boolean
  client_msg_id?: string
}

export interface Video {
  id: number
  public_id: string
  title: string
  description: string
  duration: number
  cover_url: string
  play_url?: string
  play_count: number
  like_count: number
  status: string
  author_name?: string
  author_avatar?: string
  created_at: string
}

export interface AuthResult {
  access_token: string
  refresh_token: string
  token_type: string
  expires_in: number
  user: PublicUser
}

/** A paid (or free) offer on a post or channel. */
export interface Listing {
  id: number
  public_id: string
  seller_id: number
  title: string
  summary: string
  cover_url: string
  kind: 'post' | 'channel'
  target_id: number
  price_cents: number
  currency: string
  status: 'draft' | 'active' | 'archived'
  sales: number
  revenue_cents: number
  created_at?: string
  seller_name?: string
  seller_avatar?: string
  target_title?: string
  target_url?: string
  owned?: boolean
  is_seller?: boolean
  purchases?: number
}

/** Buy card attached to a locked post. */
export interface Paywall {
  listing_id: number
  public_id: string
  title: string
  price_cents: number
  currency: string
  seller_id: number
  seller_name: string
}

export interface Entitlement {
  id: number
  kind: string
  target_id: number
  listing_id: number
  order_id: number
  granted_at: string
  expires_at?: string | null
  listing?: Listing
}

export const marketplaceApi = {
  listings: (params: Record<string, unknown> = {}) => api.get<Paged<Listing>>('/marketplace/listings', params),
  listing: (id: string | number) => api.get<Listing>(`/marketplace/listings/${id}`),
  create: (payload: Record<string, unknown>) => api.post<Listing>('/marketplace/listings', payload),
  update: (id: number, payload: Record<string, unknown>) => api.patch<Listing>(`/marketplace/listings/${id}`, payload),
  archive: (id: number) => api.del(`/marketplace/listings/${id}`),
  purchase: (id: number) => api.post<Record<string, any>>(`/marketplace/listings/${id}/purchase`),
  pay: (orderNo: string, provider = 'manual') =>
    api.post<Record<string, any>>(`/marketplace/orders/${orderNo}/pay`, { provider }),
  entitlements: () => api.get<Paged<Entitlement>>('/marketplace/entitlements'),
  stats: () => api.get<{ listings: number; active: number; sales: number; revenue_cents: number; purchases?: number }>('/marketplace/stats'),
}

export const authApi = {
  login: (identifier: string, password: string, totp = '', captchaTicket = '') =>
    api.post<AuthResult>('/auth/login', {
      identifier,
      password,
      totp_code: totp,
      captcha_ticket: captchaTicket,
      device_id: localStorage.getItem('of.device') || '',
    }),
  config: () =>
    api.get<{
      registration_enabled: boolean
      email_code_required: boolean
      captcha_required: boolean
      captcha_kind: 'glyph' | 'orbit'
      mail_configured: boolean
      mail_driver: string
      sms_configured: boolean
      password_min_length: number
      invite_required: boolean
      terms_required: boolean
    }>('/auth/config'),
  available: (username: string) =>
    api.get<{ username: string; available: boolean; reason: string }>('/auth/available', { username }),
  register: (payload: {
    username: string
    email: string
    password: string
    agree_terms: boolean
    code?: string
    captcha_ticket?: string
  }) => api.post<AuthResult>('/auth/register', payload),
  logout: () => api.post<{ logged_out: boolean }>('/auth/logout'),
  me: () => api.get<PublicUser>('/me'),
  updateProfile: (payload: Record<string, unknown>) => api.patch('/me/profile', payload),
  sessions: () => api.get<Array<Record<string, unknown>>>('/auth/sessions'),
  changePassword: (old_password: string, new_password: string) =>
    api.post('/auth/password', { old_password, new_password }),
};

export interface CaptchaChallenge {
  challenge_id: string
  kind: 'glyph' | 'orbit'
  image: string
  width?: number
  height?: number
  prompt: string
  expires_in: number
}

export const captchaApi = {
  new: (kind: 'glyph' | 'orbit' = 'glyph') => api.get<CaptchaChallenge>('/captcha', { kind }),
  solve: (challenge_id: string, answer: string) => api.post<{ ticket: string; expires_in: number }>('/captcha/solve', { challenge_id, answer }),
}

export const verificationApi = {
  send: (payload: { channel: 'email' | 'sms'; target: string; purpose: string; captcha_ticket?: string }) =>
    api.post<{ sent: boolean; expires_in?: number; dev_code?: string }>('/verification/send', payload),
  verify: (payload: { channel: string; target: string; purpose: string; code: string }) =>
    api.post<{ valid: boolean }>('/verification/verify', payload),
}

export const contentApi = {
  categories: () => api.get<Category[]>('/categories'),
  posts: (params: Record<string, unknown>) => api.get<Paged<Post>>('/posts', params),
  post: (id: string | number) => api.get<Post>(`/posts/${id}`),
  createPost: (payload: Record<string, unknown>) => api.post<Post>('/posts', payload),
  updatePost: (id: number, payload: Record<string, unknown>) => api.patch<Post>(`/posts/${id}`, payload),
  deletePost: (id: number, reason = '') => api.del(`/posts/${id}`, { reason }),
  likePost: (id: number) => api.post<{ liked: boolean; like_count: number }>(`/posts/${id}/like`),
  favoritePost: (id: number) => api.post<{ favorited: boolean }>(`/posts/${id}/favorite`),
  related: (id: number) => api.get<{ items: Post[] }>(`/posts/${id}/related`),
  favorites: (params: Record<string, unknown> = {}) => api.get<Paged<Post>>('/me/favorites', params),
  drafts: (params: Record<string, unknown> = {}) => api.get<Paged<Post>>('/me/drafts', params),
  comments: (id: number, params: Record<string, unknown>) => api.get<Paged<Comment>>(`/posts/${id}/comments`, params),
  comment: (id: number, content: string, parent_id = 0) => api.post<Comment>(`/posts/${id}/comments`, { content, parent_id }),
  deleteComment: (id: number) => api.del(`/comments/${id}`),
  likeComment: (id: number) => api.post<{ liked: boolean; like_count: number }>(`/comments/${id}/like`),
  feed: (params: Record<string, unknown>) => api.get<Paged<Post>>('/feed', params),
  trendingTags: () => api.get<Array<{ id: number; name: string; post_count: number }>>('/tags/trending'),
  search: (q: string, kind = 'all') => api.get<Record<string, unknown>>('/search', { q, kind }),
  suggest: (q: string) => api.get<string[]>('/search/suggest', { q }),
}

export interface OAuthProviderView {
  key: string
  label: string
  auth_url: string
  token_url: string
  user_info_url: string
  scopes: string
  note: string
  console_hint: string
  supports_pkce: boolean
  enabled: boolean
  client_id: string
  configured: boolean
  client_secret: string
  callback_url: string
  redirect_url: string
}

export interface OAuthAdminConfig {
  enabled: boolean
  callback_url: string
  providers: OAuthProviderView[]
}

export interface MailTemplates {
  verify_subject: string
  verify_html: string
  notify_subject: string
  notify_html: string
  vars: string[]
  presets: Array<{
    key: string
    label: string
    note: string
    verify_subject: string
    verify_html: string
    notify_subject: string
    notify_html: string
  }>
  defaults: {
    verify_subject: string
    verify_html: string
    notify_subject: string
    notify_html: string
  }
}

export interface AdminKeyInfo {
  configured: boolean
  username: string
  created_at: string
}

export const adminKeyApi = {
  info: () => api.get<AdminKeyInfo>('/admin/admin-key'),
  rotate: (username: string) => api.post<{ admin_key: string; username: string }>('/admin/admin-key', { username }),
  clear: () => api.del<{ cleared: boolean }>('/admin/admin-key'),
}

export const mailTemplateApi = {
  get: () => api.get<MailTemplates>('/admin/mail/templates'),
  save: (payload: Partial<MailTemplates>) => api.post<MailTemplates>('/admin/mail/templates', payload),
}

export const oauthApi = {
  providers: () => api.get<Array<{ name: string; url: string }>>('/oauth/providers'),
  admin: () => api.get<OAuthAdminConfig>('/admin/oauth'),
  configure: (payload: Record<string, unknown>) => api.post<OAuthAdminConfig>('/admin/oauth/configure', payload),
}

export interface TagPreference {
  tag: string
  following: boolean
  muted: boolean
}

export const tagApi = {
  preferences: () => api.get<TagPreference[]>('/me/tag-preferences'),
  set: (tag: string, following: boolean, muted: boolean) =>
    api.post<TagPreference[]>('/me/tag-preferences', { tag, following, muted }),
}

export const userApi = {
  profile: (id: string | number) => api.get<PublicUser & Record<string, unknown>>(`/users/${id}`),
  follow: (id: number) => api.post<{ following: boolean; pending?: boolean }>(`/users/${id}/follow`),
  unfollow: (id: number) => api.del(`/users/${id}/follow`),
  followers: (id: number) => api.get<Paged<PublicUser>>(`/users/${id}/followers`),
  following: (id: number) => api.get<Paged<PublicUser>>(`/users/${id}/following`),
  block: (id: number) => api.post(`/users/${id}/block`),
  unblock: (id: number) => api.del(`/users/${id}/block`),
  suggested: () => api.get<PublicUser[]>('/users/suggested'),
}

export interface UserPreferences {
  locale?: 'zh' | 'en'
  watermark_mode: 'off' | 'name' | 'id'
  watermark_name: string
  watermark_id: string
  choices: string[]
  supported: boolean
}

export const preferencesApi = {
  get: () => api.get<UserPreferences>('/me/preferences'),
  setWatermark: (mode: string) => api.put<UserPreferences>('/me/preferences', { watermark_mode: mode }),
  setLocale: (locale: 'zh' | 'en') => api.put<UserPreferences>('/me/preferences', { locale }),
}

export const reportApi = {
  create: (targetType: string, targetId: number, reason: string, detail = '') =>
    api.post('/reports', { target_type: targetType, target_id: targetId, reason, detail }),
}

export const notificationApi = {
  list: (params: Record<string, unknown>) => api.get<{ items: NotificationItem[]; page: PageMeta; unread: number }>('/notifications', params),
  count: () => api.get<{ count: number }>('/notifications/count'),
  read: (ids: number[], all = false) => api.post('/notifications/read', { ids, all }),
  prefs: () => api.get<Record<string, boolean>>('/notifications/prefs'),
  savePrefs: (prefs: Record<string, boolean>) => api.put('/notifications/prefs', prefs),
}

export const chatApi = {
  conversations: () => api.get<Conversation[]>('/conversations'),
  openDirect: (peer_id: number) => api.post<Conversation>('/conversations/direct', { peer_id }),
  createGroup: (title: string, member_ids: number[]) => api.post<Conversation>('/conversations/group', { title, member_ids }),
  messages: (id: number, before = 0, limit = 30) => api.get<{ items: Message[]; has_more: boolean }>(`/conversations/${id}/messages`, { before, limit }),
  send: (id: number, body: string, client_msg_id: string) => api.post<Message>(`/conversations/${id}/messages`, { body, client_msg_id }),
  read: (id: number, last_id: number) => api.post(`/conversations/${id}/read`, { last_id }),
  members: (id: number) => api.get<PublicUser[]>(`/conversations/${id}/members`),
  addMembers: (id: number, member_ids: number[]) => api.post(`/conversations/${id}/members`, { member_ids }),
  removeMember: (id: number, uid: number) => api.del(`/conversations/${id}/members/${uid}`),
}

export const videoApi = {
  list: (params: Record<string, unknown> = {}) => api.get<Paged<Video>>('/videos', params),
  detail: (id: number) => api.get<Video & { hls_url?: string; play_url: string }>(`/videos/${id}`),
  initUpload: (filename: string, mime: string, total_size: number) =>
    api.post<{ upload_id: string; chunk_size: number; total_parts: number; received_parts: number[] }>('/videos/upload', { filename, mime, total_size }),
  uploadPart: async (uploadId: string, part: number, chunk: Blob) => {
    const res = await fetch(`/api/v1/videos/upload/${uploadId}/parts?part=${part}`, {
      method: 'PUT',
      headers: { Authorization: `Bearer ${localStorage.getItem('of.access') || ''}` },
      body: chunk,
    })
    return res.json()
  },
  complete: (uploadId: string, title: string, description: string, publish = true) =>
    api.post<Video>(`/videos/upload/${uploadId}/complete`, { title, description, publish }),
  like: (id: number) => api.post<{ liked: boolean; like_count: number }>(`/videos/${id}/like`),
  publish: (id: number) => api.post(`/videos/${id}/publish`),
}

export interface ChannelRequirements {
  required_followers: number
  followers: number
  allowed: boolean
  staff: boolean
  reason?: string
}

export const channelApi = {
  mine: () => api.get<Channel[]>('/channels/mine'),
  requirements: () => api.get<ChannelRequirements>('/channels/requirements'),
  create: (payload: Record<string, unknown>) => api.post<Channel>('/channels', payload),
  list: (params: Record<string, unknown> = {}) => api.get<Paged<{ channel: Channel; subscribed: boolean }>>('/channels', params),
  detail: (slug: string) => api.get<{ channel: Channel; owner?: PublicUser; subscribed: boolean }>(`/channels/${slug}`),
  subscribe: (id: number) => api.post<Record<string, unknown>>(`/channels/${id}/subscribe`),
  unsubscribe: (id: number) => api.del(`/channels/${id}/subscribe`),
}

export interface LiveSession {
  id: number
  host_id: number
  title: string
  summary: string
  cover_url: string
  provider: string
  embed_url?: string
  status: 'scheduled' | 'live' | 'ended' | 'cancelled'
  visibility: string
  chat_enabled: boolean
  starts_at?: string | null
  started_at?: string | null
  ended_at?: string | null
  viewer_count: number
  reminder_count: number
  post_id: number
  host_name: string
  host_username: string
  host_avatar: string
  is_host: boolean
  reminded: boolean
  can_manage: boolean
  embeddable: boolean
  created_at: string
}

export interface LiveMessage {
  id: number
  live_id: number
  user_id: number
  content: string
  username: string
  avatar_url: string
  created_at: string
}

export const liveApi = {
  list: (params: Record<string, unknown> = {}) => api.get<Paged<LiveSession>>('/live', params),
  detail: (id: number | string) => api.get<LiveSession>(`/live/${id}`),
  create: (payload: Record<string, unknown>) => api.post<LiveSession>('/live', payload),
  update: (id: number, payload: Record<string, unknown>) => api.patch<LiveSession>(`/live/${id}`, payload),
  start: (id: number) => api.post<LiveSession>(`/live/${id}/start`),
  end: (id: number) => api.post<LiveSession>(`/live/${id}/end`),
  join: (id: number) => api.post<{ viewer_count: number }>(`/live/${id}/join`),
  remind: (id: number) => api.post<{ reminded: boolean; reminder_count: number }>(`/live/${id}/reminder`),
  unremind: (id: number) => api.del<{ reminded: boolean; reminder_count: number }>(`/live/${id}/reminder`),
  messages: (id: number) => api.get<{ items: LiveMessage[] }>(`/live/${id}/messages`),
  send: (id: number, content: string) => api.post<LiveMessage>(`/live/${id}/messages`, { content }),
}

export interface Collection {
  id: number
  public_id: string
  owner_id: number
  title: string
  slug: string
  summary: string
  cover_url: string
  visibility: string
  post_count: number
  owner_name: string
  owner_handle: string
  owner_avatar: string
  is_owner: boolean
  can_edit: boolean
  subscribed: boolean
  subscriber_count: number
  items?: Post[]
  created_at: string
  updated_at: string
}

export const collectionApi = {
  list: (params: Record<string, unknown> = {}) => api.get<Paged<Collection>>('/collections', params),
  detail: (slug: string) => api.get<Collection>(`/collections/${slug}`),
  create: (payload: Record<string, unknown>) => api.post<Collection>('/collections', payload),
  update: (id: number, payload: Record<string, unknown>) => api.patch<Collection>(`/collections/${id}`, payload),
  remove: (id: number) => api.del(`/collections/${id}`),
  addItem: (id: number, postID: number, note = '') => api.post<Collection>(`/collections/${id}/items`, { post_id: postID, note }),
  removeItem: (id: number, postID: number) => api.del(`/collections/${id}/items/${postID}`),
  reorder: (id: number, postIDs: number[]) => api.patch<{ reordered: boolean }>(`/collections/${id}/order`, { post_ids: postIDs }),
  subscribe: (slug: string) => api.post<Collection>(`/collections/${slug}/subscribe`),
  unsubscribe: (slug: string) => api.del<Collection>(`/collections/${slug}/subscribe`),
  mySubscriptions: (params: Record<string, unknown> = {}) => api.get<Paged<Collection>>('/me/collection-subscriptions', params),
}

export interface APIKey {
  id: number
  name: string
  prefix: string
  scopes: string[]
  ip_whitelist: string
  expires_at?: string | null
  last_used_at?: string | null
  call_count: number
  revoked_at?: string | null
  created_at: string
  key?: string
}

export const apiKeyApi = {
  list: () => api.get<{ items: APIKey[] }>('/me/api-keys'),
  create: (payload: Record<string, unknown>) => api.post<APIKey>('/me/api-keys', payload),
  revoke: (id: number) => api.del<{ revoked: boolean }>(`/me/api-keys/${id}`),
}

export interface Webhook {
  id: number
  url: string
  events: string
  active: boolean
  fail_count: number
  created_at: string
}

export interface WebhookDelivery {
  id: number
  event: string
  status: string
  attempts: number
  last_error: string
  delivered_at?: string | null
  created_at: string
}

export const webhookApi = {
  list: () => api.get<{ items: Webhook[]; catalogue: string[] }>('/me/webhooks'),
  create: (payload: Record<string, unknown>) => api.post<{ webhook: Webhook; secret: string }>('/me/webhooks', payload),
  update: (id: number, payload: Record<string, unknown>) => api.patch<Webhook>(`/me/webhooks/${id}`, payload),
  remove: (id: number) => api.del(`/me/webhooks/${id}`),
  test: (id: number) => api.post<{ delivered: boolean }>(`/me/webhooks/${id}/test`),
  deliveries: (id: number) => api.get<{ items: WebhookDelivery[] }>(`/me/webhooks/${id}/deliveries`),
}

export const pointsApi = {
  overview: () => api.get<Record<string, unknown>>('/points'),
  checkin: () => api.post<{ reward: number; streak: number }>('/points/checkin'),
  tasks: () => api.get<Array<{ task: { code: string; title: string; description: string; reward: number; target: number }; progress: number; claimed: boolean; done: boolean }>>('/tasks'),
  claim: (code: string) => api.post<{ points: number }>(`/tasks/${code}/claim`),
  badges: () => api.get<{ catalogue: Array<Record<string, unknown>>; mine: Array<Record<string, unknown>> }>('/badges'),
  leaderboard: () => api.get<PublicUser[]>('/points/leaderboard'),
}

export const pushApi = {
  key: () => api.get<{ enabled: boolean; public_key: string }>('/push/key'),
  subscribe: (subscription: PushSubscriptionJSON) => api.post('/push/subscribe', { subscription }),
  unsubscribe: (endpoint: string) => api.del('/push/subscribe', { endpoint }),
}

export const systemApi = {
  settings: () => api.get<Record<string, string>>('/settings'),
  modules: () => api.get<{ edition: string; modules: Record<string, boolean> }>('/modules'),
  health: () => api.get<Record<string, unknown>>('/healthz'),
  installStatus: () => api.get<Record<string, unknown>>('/install/status'),
  install: (payload: Record<string, unknown>) => api.post<Record<string, unknown>>('/install', payload),
  plans: () => api.get<Array<Record<string, unknown>>>('/plans'),
}
