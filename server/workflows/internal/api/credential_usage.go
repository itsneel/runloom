package api

import "github.com/itsneel/runloom/workflows/internal/config"

type credentialUsage struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

func teamCredentialUsage(setting string, used int) (credentialUsage, error) {
	limit, err := config.TeamLimit(setting)
	return credentialUsage{Used: used, Limit: limit}, err
}
