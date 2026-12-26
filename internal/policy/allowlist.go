package policy

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"unicode"
)

type entryKind int

const (
	entryExact entryKind = iota
	entryWildcard
	entryCIDR
)

type allowEntry struct {
	kind    entryKind
	domain  string
	network *net.IPNet
}

type Target struct {
	Host string
	IP   net.IP
	IsIP bool
}

func validateDomain(host string) error {
	if host == "" {
		return errors.New("域名不能为空")
	}
	if len(host) > 253 {
		return errors.New("域名长度超过 253 个字符")
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return errors.New("域名标签格式无效")
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return errors.New("域名必须至少包含两个标签")
	}
	last := labels[len(labels)-1]
	allDigits := true
	for _, r := range last {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return errors.New("域名顶级标签不能为纯数字")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return errors.New("域名标签长度无效")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return errors.New("域名标签不能以连字符开头或结尾")
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return errors.New("域名包含非法字符")
		}
	}
	return nil
}

func parseAllowEntry(raw string) (allowEntry, error) {
	entry := strings.ToLower(strings.TrimSpace(raw))
	if entry == "" {
		return allowEntry{}, errors.New("允许列表条目不能为空")
	}
	if strings.Contains(entry, "/") {
		_, network, err := net.ParseCIDR(entry)
		if err != nil {
			return allowEntry{}, fmt.Errorf("CIDR 网段格式无效：%s", raw)
		}
		if network.IP.To4() != nil {
			network.IP = network.IP.To4()
			ones, bits := network.Mask.Size()
			network.Mask = net.CIDRMask(ones, bits)
		}
		return allowEntry{kind: entryCIDR, network: network}, nil
	}
	if strings.HasPrefix(entry, "*.") {
		base := strings.TrimPrefix(entry, "*.")
		if err := validateDomain(base); err != nil {
			return allowEntry{}, fmt.Errorf("通配域名格式无效（%s）：%w", raw, err)
		}
		return allowEntry{kind: entryWildcard, domain: base}, nil
	}
	if net.ParseIP(entry) != nil {
		return allowEntry{}, errors.New("IP 地址必须以 CIDR 网段形式写入允许列表")
	}
	if err := validateDomain(entry); err != nil {
		return allowEntry{}, fmt.Errorf("域名格式无效（%s）：%w", raw, err)
	}
	return allowEntry{kind: entryExact, domain: entry}, nil
}

func NormalizeAllowlistEntry(raw string) (string, error) {
	entry, err := parseAllowEntry(raw)
	if err != nil {
		return "", err
	}
	switch entry.kind {
	case entryCIDR:
		return entry.network.String(), nil
	case entryWildcard:
		return "*." + entry.domain, nil
	default:
		return entry.domain, nil
	}
}

func ValidateAllowlistEntry(raw string) error {
	_, err := parseAllowEntry(raw)
	return err
}

func NormalizeTarget(raw string) (Target, error) {
	if raw == "" {
		return Target{}, errors.New("目标不能为空")
	}
	if len(raw) > 253 {
		return Target{}, errors.New("目标长度超过限制")
	}
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return Target{}, errors.New("目标不能包含空白或控制字符")
		}
	}
	lower := strings.ToLower(raw)
	if strings.HasSuffix(lower, ".") {
		lower = strings.TrimSuffix(lower, ".")
	}
	if ip := net.ParseIP(lower); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		}
		return Target{Host: ip.String(), IP: ip, IsIP: true}, nil
	}
	if strings.ContainsAny(lower, ":/@?#\\%[]") {
		return Target{}, errors.New("目标格式无效")
	}
	if err := validateDomain(lower); err != nil {
		return Target{}, err
	}
	return Target{Host: lower}, nil
}

func MatchAllowlist(allowlist []string, rawTarget string) (bool, error) {
	target, err := NormalizeTarget(rawTarget)
	if err != nil {
		return false, err
	}
	for _, raw := range allowlist {
		entry, err := parseAllowEntry(raw)
		if err != nil {
			continue
		}
		switch entry.kind {
		case entryCIDR:
			if target.IsIP && entry.network.Contains(target.IP) {
				return true, nil
			}
		case entryExact:
			if !target.IsIP && entry.domain == target.Host {
				return true, nil
			}
		case entryWildcard:
			if !target.IsIP && target.Host != entry.domain && strings.HasSuffix(target.Host, "."+entry.domain) {
				return true, nil
			}
		}
	}
	return false, nil
}
