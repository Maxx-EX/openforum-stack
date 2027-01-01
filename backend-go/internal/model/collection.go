package model

// Collection is an ordered set of posts — a series, a reading list, a course
// syllabus. It is deliberately owner-scoped: a curator assembles their own
// work, and the ordering carries meaning that a tag cannot express.
type Collection struct {
	Base
	PublicID   string `gorm:"size:36;uniqueIndex;not null" json:"public_id"`
	OwnerID    uint64 `gorm:"index;not null" json:"owner_id"`
	Title      string `gorm:"size:160;not null" json:"title"`
	Slug       string `gorm:"size:80;uniqueIndex;not null" json:"slug"`
	Summary    string `gorm:"size:512" json:"summary"`
	CoverURL   string `gorm:"size:512" json:"cover_url"`
	Visibility string `gorm:"size:16;default:public" json:"visibility"`
	PostCount  int64  `gorm:"default:0" json:"post_count"`
}

// CollectionItem is one post inside a collection. Position is authoritative;
// the unique pair stops a curator from adding the same post twice.
type CollectionItem struct {
	Base
	CollectionID uint64 `gorm:"uniqueIndex:idx_collection_post;not null" json:"collection_id"`
	PostID       uint64 `gorm:"uniqueIndex:idx_collection_post;not null" json:"post_id"`
	Position     int    `gorm:"default:0" json:"position"`
	Note         string `gorm:"size:255" json:"note"`
}

// CollectionSubscription is a reader following a series; new items fan out as
// one in-app notification per subscriber.
type CollectionSubscription struct {
	Base
	CollectionID uint64 `gorm:"uniqueIndex:idx_collection_sub;not null" json:"collection_id"`
	UserID       uint64 `gorm:"uniqueIndex:idx_collection_sub;index;not null" json:"user_id"`
}
