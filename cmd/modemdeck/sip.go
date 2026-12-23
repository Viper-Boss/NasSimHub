package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/human-agent65535/modemdeck/internal/httpapi"
	"github.com/human-agent65535/modemdeck/internal/siphub"
)

func sipARISettings() (string, string, string) {
	address := os.Getenv("MODEMDECK_SIP_ARI_URL")
	if address == "" {
		address = "http://127.0.0.1:8088/ari"
	}
	password := os.Getenv("MODEMDECK_SIP_ARI_PASSWORD")
	if path := os.Getenv("MODEMDECK_SIP_ARI_PASSWORD_FILE"); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			password = strings.TrimSpace(string(data))
		} else {
			password = ""
		}
	}
	return address, os.Getenv("MODEMDECK_SIP_ARI_USER"), password
}

func configureManagedSIP(ctx context.Context, api *httpapi.API, logger *slog.Logger) bool {
	directory := os.Getenv("MODEMDECK_SIP_STATE_DIR")
	if directory == "" {
		return false
	}
	address, user, password := sipARISettings()
	initial := siphub.Configuration{ListenIP: "127.0.0.1", PhoneNetwork: "127.0.0.0/8", Port: 5060}
	if value := os.Getenv("MODEMDECK_SIP_LISTEN_IP"); value != "" {
		initial.ListenIP = value
	}
	if value := os.Getenv("MODEMDECK_SIP_PHONE_NETWORK"); value != "" {
		initial.PhoneNetwork = value
	}
	if value := os.Getenv("MODEMDECK_SIP_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			logger.Warn("SIP management unavailable: invalid initial port")
			return true
		}
		initial.Port = port
	}
	if err := api.StartManagedSIP(ctx, directory, initial, address, user, password); err != nil {
		logger.Warn("SIP management unavailable", "error", err)
	}
	return true
}

func runSIP(ctx context.Context, api *httpapi.API, logger *slog.Logger) {
	path := os.Getenv("MODEMDECK_SIP_CONFIG")
	if path == "" {
		return
	}
	config, err := siphub.Load(path)
	if err != nil {
		logger.Warn("SIP configuration unavailable", "error", err)
		return
	}
	if !config.Enabled {
		return
	}
	address, user, password := sipARISettings()
	gateway, err := api.NewSIPGateway(config, address, user, password)
	if err != nil {
		logger.Warn("SIP gateway unavailable", "error", err)
		return
	}
	if err := gateway.Serve(ctx); err != nil {
		logger.Warn("SIP gateway stopped", "error", err)
	}
}
