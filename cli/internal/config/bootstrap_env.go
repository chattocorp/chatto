package config

import "os"

// applyBootstrapEnv owns the indexed environment format for development-only
// bootstrap data that cannot be represented by fixed struct tags.
func applyBootstrapEnv(cfg *ChattoConfig) error {
	users, err := indexedEnv("CHATTO_BOOTSTRAP_USERS_", "bootstrap user", applyBootstrapUserEnvField)
	if err != nil {
		return err
	}
	if users != nil {
		cfg.Bootstrap.Users = users
	}
	bots, err := indexedEnv("CHATTO_BOOTSTRAP_BOTS_", "bootstrap bot", applyBootstrapBotEnvField)
	if err != nil {
		return err
	}
	if bots != nil {
		cfg.Bootstrap.Bots = bots
	}

	name, nameSet := os.LookupEnv("CHATTO_BOOTSTRAP_SERVER_NAME")
	rooms, roomsSet := os.LookupEnv("CHATTO_BOOTSTRAP_SERVER_ROOMS")
	if nameSet || roomsSet {
		cfg.Bootstrap.Server = &BootstrapServer{Name: name}
		if roomsSet {
			cfg.Bootstrap.Server.Rooms = splitCommaSeparatedEnv(rooms)
		}
	}
	return nil
}

func applyBootstrapBotEnvField(bot *BootstrapBot, _ string, field, value string) (bool, error) {
	switch field {
	case "LOGIN":
		bot.Login = value
	case "DISPLAY_NAME":
		bot.DisplayName = value
	case "BIO":
		bot.Bio = value
	case "OWNER_LOGIN":
		bot.OwnerLogin = value
	case "API_KEY_NAME":
		bot.APIKeyName = value
	case "CREDENTIAL_FILE":
		bot.CredentialFile = value
	case "OUTBOUND_WEBHOOK_URL":
		bot.OutboundWebhookURL = value
	case "PERMISSIONS":
		bot.Permissions = splitCommaSeparatedEnv(value)
	case "ROOMS":
		bot.Rooms = splitCommaSeparatedEnv(value)
	default:
		return false, nil
	}
	return true, nil
}

func applyBootstrapUserEnvField(user *BootstrapUser, _ string, field, value string) (bool, error) {
	switch field {
	case "LOGIN":
		user.Login = value
	case "DISPLAY_NAME":
		user.DisplayName = value
	case "EMAIL":
		user.Email = value
	case "PASSWORD":
		user.Password = value
	case "SERVER_ROLE":
		user.ServerRole = value
	default:
		return false, nil
	}
	return true, nil
}
