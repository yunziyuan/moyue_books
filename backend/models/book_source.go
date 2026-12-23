package models

import "time"

// BookSource 用户自定义 OPDS 书源（内置公开书源由代码维护，不入库）。
// 用户名与密码禁止下发前端，仅通过 has_auth 告知是否已配置凭据。
type BookSource struct {
	ID        uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID    uint      `json:"-" gorm:"not null;default:0;index:idx_book_source_user_url,unique"`
	URL       string    `json:"url" gorm:"size:1024;not null;index:idx_book_source_user_url,unique"`
	Name      string    `json:"name" gorm:"size:128;not null"`
	Kind      string    `json:"kind" gorm:"size:32;not null;default:opds"`
	Enabled   bool      `json:"enabled" gorm:"default:true"`
	Username  string    `json:"-" gorm:"size:256"`
	Password  string    `json:"-" gorm:"size:512"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
