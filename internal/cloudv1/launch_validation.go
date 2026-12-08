// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

// Package cloudv1 contains the public, tool-neutral validation contract for
// cloud.dadispace.com/v1. Declarative YAML and released IaC clients call these
// validators so Terraform/OpenTofu cannot quietly acquire different launch
// semantics.
package cloudv1

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

const APIVersion = "cloud.dadispace.com/v1"

var (
	namePattern               = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	resourceIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)
	environmentKeyPattern     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	digestPattern             = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	inputReferencePattern     = regexp.MustCompile(`^\{\{\s*\.inputs\.[a-z0-9][a-z0-9-]*\s*\}\}$`)
)

type ProjectIntent struct {
	Name        string
	DisplayName string
	Description string
}

type ApplicationPortIntent struct {
	Container int
	Protocol  string
	Scheme    string
}

type SecretBindingIntent struct {
	Environment string
	Secret      string
}

type ApplicationIntent struct {
	Name           string
	Region         string
	Image          string
	Tag            string
	Digest         string
	Replicas       int
	Ports          []ApplicationPortIntent
	Environment    map[string]string
	SecretBindings []SecretBindingIntent
}

type VirtualNetworkIntent struct {
	Name              string
	Region            string
	AddressAllocation string
	IPv4CIDR          string
}

type SecretIntent struct {
	Name     string
	HasValue bool
	Generate bool
	Length   int
}

func ValidateName(kind, name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%s name %q must be a lowercase DNS label", kind, name)
	}
	return nil
}

// IsInputReference reports whether value is a canonical Project input. Shared
// semantic validators accept unresolved references; the apply boundary resolves
// them and validates the concrete value again before any mutation.
func IsInputReference(value string) bool { return inputReferencePattern.MatchString(value) }

func ValidateProject(intent ProjectIntent) error {
	if err := ValidateName("project", intent.Name); err != nil {
		return err
	}
	if strings.TrimSpace(intent.DisplayName) == "" || len(intent.DisplayName) > 128 {
		return fmt.Errorf("project %q: display name must contain 1 to 128 characters", intent.Name)
	}
	if len(intent.Description) > 512 {
		return fmt.Errorf("project %q: description must not exceed 512 characters", intent.Name)
	}
	return nil
}

func ValidateApplication(intent ApplicationIntent) error {
	if err := ValidateName("application", intent.Name); err != nil {
		return err
	}
	if intent.Region != "" && !IsInputReference(intent.Region) && !resourceIdentifierPattern.MatchString(intent.Region) {
		return fmt.Errorf("application %q: region must be a provider-neutral region code", intent.Name)
	}
	if strings.TrimSpace(intent.Image) == "" {
		return fmt.Errorf("application %q: image is required", intent.Name)
	}
	// Digest is authoritative when both selectors are supplied. Tag remains a
	// portable provenance hint and never weakens the immutable runtime pin.
	if intent.Digest != "" && !IsInputReference(intent.Digest) && !digestPattern.MatchString(intent.Digest) {
		return fmt.Errorf("application %q: digest must be sha256 followed by 64 lowercase hexadecimal characters", intent.Name)
	}
	if intent.Replicas < 1 || intent.Replicas > 100 {
		return fmt.Errorf("application %q: replicas must be between 1 and 100", intent.Name)
	}
	seenPorts := make(map[int]bool, len(intent.Ports))
	for _, port := range intent.Ports {
		if port.Container < 1 || port.Container > 65535 {
			return fmt.Errorf("application %q: invalid container port %d", intent.Name, port.Container)
		}
		if port.Protocol != "tcp" && port.Protocol != "udp" {
			return fmt.Errorf("application %q: port %d protocol must be tcp or udp", intent.Name, port.Container)
		}
		if port.Scheme != "http" && port.Scheme != "https" {
			return fmt.Errorf("application %q: port %d scheme must be http or https", intent.Name, port.Container)
		}
		if seenPorts[port.Container] {
			return fmt.Errorf("application %q: duplicate container port %d", intent.Name, port.Container)
		}
		seenPorts[port.Container] = true
	}
	if len(intent.Environment)+len(intent.SecretBindings) > 256 {
		return fmt.Errorf("application %q: at most 256 environment variables are allowed", intent.Name)
	}
	for key := range intent.Environment {
		if !environmentKeyPattern.MatchString(key) {
			return fmt.Errorf("application %q: environment variable %q is invalid", intent.Name, key)
		}
	}
	seen := make(map[string]bool, len(intent.SecretBindings))
	for _, binding := range intent.SecretBindings {
		if !environmentKeyPattern.MatchString(binding.Environment) {
			return fmt.Errorf("application %q: secret binding environment %q is invalid", intent.Name, binding.Environment)
		}
		if err := ValidateName("secret binding target", binding.Secret); err != nil {
			return fmt.Errorf("application %q: %w", intent.Name, err)
		}
		if seen[binding.Environment] {
			return fmt.Errorf("application %q: duplicate secret binding environment %q", intent.Name, binding.Environment)
		}
		if _, exists := intent.Environment[binding.Environment]; exists {
			return fmt.Errorf("application %q: secret binding environment %q also appears in env", intent.Name, binding.Environment)
		}
		seen[binding.Environment] = true
	}
	return nil
}

func ValidateVirtualNetwork(intent VirtualNetworkIntent) error {
	if err := ValidateName("virtual network", intent.Name); err != nil {
		return err
	}
	if intent.Region == "" || (!IsInputReference(intent.Region) && !namePattern.MatchString(intent.Region)) {
		return fmt.Errorf("virtual network %q: region must be a lowercase DNS label", intent.Name)
	}
	if intent.AddressAllocation != "automatic" && intent.AddressAllocation != "custom" {
		return fmt.Errorf("virtual network %q: address allocation must be automatic or custom", intent.Name)
	}
	if intent.AddressAllocation == "automatic" && intent.IPv4CIDR != "" {
		return fmt.Errorf("virtual network %q: automatic allocation cannot set an IPv4 CIDR", intent.Name)
	}
	if intent.AddressAllocation == "custom" && intent.IPv4CIDR == "" {
		return fmt.Errorf("virtual network %q: custom allocation requires an IPv4 CIDR", intent.Name)
	}
	if intent.IPv4CIDR == "" || IsInputReference(intent.IPv4CIDR) {
		return nil
	}
	prefix, err := netip.ParsePrefix(intent.IPv4CIDR)
	if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() || !prefix.Addr().IsPrivate() || prefix.Bits() < 8 || prefix.Bits() > 30 {
		return fmt.Errorf("virtual network %q: IPv4 CIDR must be a canonical private /8 to /30 network", intent.Name)
	}
	return nil
}

func ValidateSecret(intent SecretIntent) error {
	if err := ValidateName("secret", intent.Name); err != nil {
		return err
	}
	if intent.HasValue == intent.Generate {
		return fmt.Errorf("secret %q: exactly one of value or generate is required", intent.Name)
	}
	if intent.Generate && (intent.Length < 16 || intent.Length > 4096) {
		return fmt.Errorf("secret %q: generated length must be between 16 and 4096", intent.Name)
	}
	if !intent.Generate && intent.Length != 0 {
		return fmt.Errorf("secret %q: length is only valid with generate", intent.Name)
	}
	return nil
}
