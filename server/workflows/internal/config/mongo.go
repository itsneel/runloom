package config

// MongoAppName identifies the application sharing this Workflows module.
func MongoAppName() string {
	if Value("RUNLOOM_WORKER_HEALTH_ADDRESS") != "" {
		return "runloom-worker"
	}
	return "runloom-workflows"
}
