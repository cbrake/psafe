package main

import (
	"crypto/rand"
	"errors"
	"math/big"
)

const (
	lowerChars  = "abcdefghijkmnopqrstuvwxyz"
	upperChars  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	digitChars  = "23456789"
	symbolChars = "!#$%&()*+,-./:;<=>?@[]^_{}~"
)

// generatePassword returns a random password of the given length with at
// least one character from each enabled class. Look-alike characters
// (l, I, O, 0, 1) are left out so the password is easy to read and type.
func generatePassword(length int, symbols bool) (string, error) {
	classes := []string{lowerChars, upperChars, digitChars}
	if symbols {
		classes = append(classes, symbolChars)
	}
	if length < len(classes) {
		return "", errors.New("password length too short")
	}
	all := ""
	for _, c := range classes {
		all += c
	}
	out := make([]byte, length)
	for i := range out {
		set := all
		if i < len(classes) {
			set = classes[i]
		}
		ch, err := randChar(set)
		if err != nil {
			return "", err
		}
		out[i] = ch
	}
	// Shuffle so the guaranteed characters are not always first.
	for i := len(out) - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		out[i], out[j.Int64()] = out[j.Int64()], out[i]
	}
	return string(out), nil
}

func randChar(set string) (byte, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
	if err != nil {
		return 0, err
	}
	return set[n.Int64()], nil
}
