package domain

import "time"

type CorporateContact struct {
	ID         string    `json:"id"`
	ExternalID string    `json:"externalId"`
	FullName   string    `json:"fullName"`
	Phone      string    `json:"phone"`
	Email      string    `json:"email"`
	Department string    `json:"department"`
	JobTitle   string    `json:"jobTitle"`
	Active     bool      `json:"active"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type ADSyncContactInput struct {
	ExternalID string `json:"externalId"`
	FullName   string `json:"fullName"`
	Phone      string `json:"phone"`
	Email      string `json:"email"`
	Department string `json:"department"`
	JobTitle   string `json:"jobTitle"`
}

type ADSyncInput struct {
	FullSync bool                 `json:"fullSync"`
	Contacts []ADSyncContactInput `json:"contacts"`
}

type ADSyncResult struct {
	Created         int `json:"created"`
	Updated         int `json:"updated"`
	Deactivated     int `json:"deactivated"`
	EnqueuedDevices int `json:"enqueuedDevices"`
}
