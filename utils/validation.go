package utils

import "strings"

func ParseCodes(s string) ([]string, error) {
	strings.Split(s, ",")
	for i := 0; i < len(s); i++ {
		CardFromCode

	}
	return []string{}, nil
}
