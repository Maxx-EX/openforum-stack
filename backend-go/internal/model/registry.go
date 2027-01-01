package model

// AllModels is the ordered migration set. Order matters for foreign keys.
func AllModels() []interface{} {
	return []interface{}{
		// identity
		&User{}, &UserProfile{}, &UserSetting{}, &UserSession{}, &OAuthAccount{},
		&OAuthState{}, &SecurityEvent{}, &LoginAttempt{}, &VerificationCode{},
		&Challenge{}, &BannedIP{},
		// social graph
		&Follow{}, &FollowRequest{}, &Block{}, &ProfileVisit{},
		// content
		&Category{}, &CategoryModerator{}, &CategorySubscription{}, &Tag{}, &TagFollow{},
		&Post{}, &PostLike{}, &PostFavorite{}, &Comment{}, &CommentLike{},
		&Video{}, &VideoFile{}, &VideoTranscode{}, &VideoLike{}, &VideoPlayRecord{},
		&Channel{}, &ChannelSubscription{},
		&LiveSession{}, &LiveReminder{}, &LiveMessage{},
		&Collection{}, &CollectionItem{}, &CollectionSubscription{},
		// messaging
		&Conversation{}, &ConversationMember{}, &Message{}, &MessageReceipt{},
		&GroupInvite{}, &PresenceEntry{},
		// platform
		&SystemSetting{}, &AuditLog{}, &Role{}, &Permission{}, &RolePermission{},
		&UserRole{}, &APIKey{}, &Webhook{}, &WebhookDelivery{},
		&Notification{}, &Report{}, &SensitiveWord{}, &MediaObject{}, &UploadSession{},
		&PushSubscription{},
		&Listing{}, &Entitlement{},
		// gamification
		&PointsAccount{}, &PointsTransaction{}, &DailyRewardLimit{},
		&Badge{}, &UserBadge{}, &Task{}, &TaskProgress{},
		// commerce
		&MembershipPlan{}, &Subscription{}, &Order{}, &PaymentRecord{},
		// verification
		&CertificationRequest{}, &CertificationMaterial{}, &MaterialAccessLog{},
		// ecosystem
		&Plugin{}, &PluginVersion{}, &PluginPermission{}, &PluginLog{},
		// infra
		&InstallState{}, &IdempotencyKey{},
	}
}
