package domain

import "time"

type CatalogApp struct {
	ID               string    `json:"id"`
	PackageName      string    `json:"packageName"`
	Title            string    `json:"title"`
	DisplayName      string    `json:"displayName"`
	Source           string    `json:"source"` // "custom_apk" | "play_store"
	IconURL          *string   `json:"iconUrl,omitempty"`
	Developer        *string   `json:"developer,omitempty"`
	ShortDescription *string   `json:"shortDescription,omitempty"`
	ExternalURL      *string   `json:"externalUrl,omitempty"`
	DownloadURL      *string   `json:"downloadUrl,omitempty"`
	ObjectKey        *string   `json:"objectKey,omitempty"`
	StorageProvider  string    `json:"storageProvider"`
	SHA256           *string   `json:"sha256,omitempty"`
	SizeBytes        *int64    `json:"sizeBytes,omitempty"`
	VersionName      *string   `json:"versionName,omitempty"`
	VersionCode      *int64    `json:"versionCode,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type PlayStoreAppResult struct {
	PackageName      string `json:"packageName"`
	Title            string `json:"title"`
	Developer        string `json:"developer"`
	IconURL          string `json:"iconUrl"`
	ShortDescription string `json:"shortDescription"`
	PlayURL          string `json:"playUrl"`
}

type CreatePlayStoreAppInput struct {
	PackageName      string `json:"packageName"`
	Title            string `json:"title"`
	Developer        string `json:"developer"`
	IconURL          string `json:"iconUrl"`
	ShortDescription string `json:"shortDescription"`
}

type CreateCustomAPKInput struct {
	PackageName     string `json:"packageName"`
	Title           string `json:"title"`
	ExternalURL     string `json:"externalUrl"`
	ObjectKey       string `json:"objectKey"`
	StorageProvider string `json:"storageProvider"`
	SHA256          string `json:"sha256"`
	SizeBytes       int64  `json:"sizeBytes"`
	VersionName     string `json:"versionName"`
	VersionCode     int64  `json:"versionCode"`
}

type UpdateCatalogAppInput struct {
	Title       *string `json:"title"`
	DisplayName *string `json:"displayName"`
	PackageName *string `json:"packageName"`
	ExternalURL *string `json:"externalUrl"`
}

type DeployCatalogAppInput struct {
	GroupID string `json:"groupId"`
}
