/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package network

import (
	"encoding/json"
	"fmt"
	"strings"
)

func validateExistingKCNLocalDNS(raw, ip string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var config struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return fmt.Errorf("parse existing KCN configuration: %w", err)
	}
	for _, line := range strings.Split(config.Data["intranetNetworks"], "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "-" && strings.Trim(fields[1], "\"'") == ip+"/32" {
			return nil
		}
	}
	return fmt.Errorf("existing KCN configuration does not contain NodeLocalDNS route %s/32; automatic changes to an existing VPC are not supported", ip)
}
