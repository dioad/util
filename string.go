package util

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"text/template"
)

// ExpandStringTemplate expands a string template with data.
func ExpandStringTemplate(templateString string, data any) (string, error) {
	tmpl, err := template.New("tmpl").Parse(templateString)
	if err != nil {
		return "", err
	}
	buf := &bytes.Buffer{}
	err = tmpl.Execute(buf, data)
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

// InSlice checks if a string is present in a slice of strings.
func InSlice(s string, slice []string) bool {
	return slices.Contains(slice, s)
}

// Truncate returns a truncated string with an ellipsis if it exceeds the max length.
func Truncate(s string, max uint) string {
	if uint(len(s)) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}

// MaskedString provides a way to handle sensitive string values while preventing
// accidental exposure in logs or user interfaces. When the string is displayed
// or logged, it shows a masked version instead of the actual sensitive value.
// Note: This is not a secure storage mechanism as it still uses a string as the
// underlying type, but it helps prevent accidental exposure.
type MaskedString struct {
	string
	Config MaskedConfig
	// reveal makes MarshalText return the real value; see Unmasked.
	reveal bool
}

// MaskedStringDecodeHook is a Viper decode hook that converts a string to a MaskedString.
// Use this with viper.DecodeHook() when unmarshaling configuration.
//
// Example usage with Viper:
//
//	viper.Unmarshal(&config, viper.DecodeHook(util.MaskedStringDecodeHook))
func MaskedStringDecodeHook(from, to reflect.Type, data any) (any, error) {
	if from.Kind() != reflect.String || to != reflect.TypeFor[MaskedString]() {
		return data, nil
	}

	return NewMaskedString(data.(string)), nil
}

// MaskedConfig defines how a string should be masked when displayed.
type MaskedConfig struct {
	// PrefixCount is the number of characters to show at the beginning of the string
	PrefixCount uint
	// SuffixCount is the number of characters to show at the end of the string
	SuffixCount uint
	// Mask is the character to use for masking (defaults to "*")
	Mask string
	// MinMask is the minimum number of mask characters to show
	// If the number of characters to mask is less than MinMask,
	// the entire string will be masked
	MinMask uint
	// ObfuscateLength when true will use ObfuscatedLength instead of the actual length
	ObfuscateLength bool
	// ObfuscatedLength is the length to use when ObfuscateLength is true
	ObfuscatedLength uint
}

// masked returns the masked representation according to the configuration.
func (s MaskedString) masked() string {
	// Determine the effective length to use
	effectiveLength := uint(len(s.string))
	if s.Config.ObfuscateLength {
		effectiveLength = s.Config.ObfuscatedLength
	}

	// Validate prefix and suffix counts
	prefixCount := s.Config.PrefixCount
	if prefixCount > effectiveLength {
		prefixCount = 0
	}

	suffixCount := s.Config.SuffixCount
	if suffixCount > effectiveLength {
		suffixCount = 0
	}

	// The counts may each fit within the effective length while their sum does
	// not, in which case mask everything.
	if prefixCount+suffixCount > effectiveLength {
		prefixCount = 0
		suffixCount = 0
	}

	// Check if we need to mask the entire string
	totalUnmasked := prefixCount + suffixCount
	charsToMask := effectiveLength - totalUnmasked

	// Apply minimum mask requirement if needed
	if s.Config.MinMask > 0 && s.Config.MinMask > charsToMask {
		prefixCount = 0
		suffixCount = 0
		totalUnmasked = 0
		charsToMask = effectiveLength
	}

	// If we're trying to show more characters than exist, mask everything
	if totalUnmasked >= uint(len(s.string)) {
		prefixCount = 0
		suffixCount = 0
	}

	// Extract prefix if needed
	prefix := ""
	if prefixCount > 0 {
		prefix = s.string[:prefixCount]
	}

	// Extract suffix if needed
	suffix := ""
	if suffixCount > 0 {
		leadingChars := max(len(s.string)-int(suffixCount), 0)
		suffix = s.string[leadingChars:]
	}

	// Calculate how many mask characters to show
	paddingCount := effectiveLength - (prefixCount + suffixCount)

	// Determine which mask character to use
	maskChar := "*"
	if s.Config.Mask != "" {
		maskChar = s.Config.Mask
	}

	// Create the mask string
	mask := strings.Repeat(maskChar, int(paddingCount))

	// Combine prefix, mask, and suffix
	return fmt.Sprintf("%s%s%s", prefix, mask, suffix)
}

// String returns a masked version of the string according to the configuration.
// This method is called when the string is printed or logged.
// Use a value receiver so both value and pointer formatting are masked.
func (s MaskedString) String() string {
	return s.masked()
}

// Format ensures all fmt verbs use masked output.
func (s MaskedString) Format(f fmt.State, c rune) {
	io.WriteString(f, s.masked())
}

// GoString masks output for %#v formatting too.
func (s MaskedString) GoString() string { return s.masked() }

// UnmaskedString returns the original, unmasked string.
// Use this method with caution as it exposes the sensitive value.
func (s MaskedString) UnmaskedString() string {
	return s.string
}

// MarshalText returns the masked value, so that marshaling a struct, to log it
// for instance, does not expose the secret. Use Unmasked to marshal the real
// value; reading a masked one back does not recover it.
func (s MaskedString) MarshalText() ([]byte, error) {
	if s.reveal {
		return []byte(s.string), nil
	}
	return []byte(s.String()), nil
}

// UnmarshalText stores data as the unmasked value. A non-empty value with no
// Config of its own has its length obfuscated, as with NewMaskedString.
func (s *MaskedString) UnmarshalText(data []byte) error {
	s.string = string(data)
	if s.string != "" && s.Config == (MaskedConfig{}) {
		s.Config = defaultMaskedConfig(s.string)
	}
	return nil
}

// maskedStringLength returns a random mask length for s, which is at least 1 so
// that a masked value never looks like an empty one.
func maskedStringLength(s string) uint {
	baseLength := int(1.5 * float32(len(s)))
	if baseLength == 0 {
		baseLength = 8
	}

	// Use crypto/rand for more secure random number generation
	n, err := rand.Int(rand.Reader, big.NewInt(int64(baseLength)))
	if err != nil {
		// Fallback to a simple calculation if random generation fails
		return uint(max(baseLength/2, 1))
	}
	return uint(n.Int64()) + 1
}

// defaultMaskedConfig masks all of s, at a random length.
func defaultMaskedConfig(s string) MaskedConfig {
	return MaskedConfig{
		ObfuscateLength:  true,
		ObfuscatedLength: maskedStringLength(s),
	}
}

// NewMaskedString creates a new MaskedString with default configuration.
// By default, the string will be completely masked with asterisks (*) and
// will have a randomized length to prevent length-based information leakage.
//
// Example usage:
//
//	password := util.NewMaskedString("sensitive-password")
//	fmt.Println(password) // Prints something like "**********"
//
//	// Configure to show first and last character
//	password.Config.PrefixCount = 1
//	password.Config.SuffixCount = 1
//	fmt.Println(password) // Prints something like "s********d"
//
//	// Use a different mask character
//	password.Config.Mask = "•"
//	fmt.Println(password) // Prints something like "s••••••••d"
//
//	// Access the original value when needed (use with caution)
//	originalPassword := password.UnmaskedString()
func NewMaskedString(s string) *MaskedString {
	m := &MaskedString{
		string: s,
		Config: defaultMaskedConfig(s),
	}

	return m
}
