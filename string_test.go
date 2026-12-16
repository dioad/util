package util

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExpandStringTemplate(t *testing.T) {
	type testStruct struct {
		One string
		Two string
	}
	data := testStruct{
		One: "one",
		Two: "two",
	}
	templateString := "{{.One}} {{.Two}}"
	result, err := ExpandStringTemplate(templateString, data)
	if err != nil {
		t.Errorf("unexpected error: %s", err)
	}
	if result != "one two" {
		t.Errorf("expected 'one two' got '%s'", result)
	}
}

func TestInSlice(t *testing.T) {
	slice := []string{"a", "b", "c"}
	if !InSlice("a", slice) {
		t.Errorf("expected true for 'a'")
	}
	if InSlice("d", slice) {
		t.Errorf("expected false for 'd'")
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		s        string
		max      uint
		expected string
	}{
		{"hello world", 15, "hello world"},
		{"hello world", 11, "hello world"},
		{"hello world", 8, "hello..."},
		{"hello world", 3, "hel"},
		{"hello world", 1, "h"},
		{"", 5, ""},
	}
	for _, tt := range tests {
		result := Truncate(tt.s, tt.max)
		if result != tt.expected {
			t.Errorf("Truncate(%s, %d) = %s, expected %s", tt.s, tt.max, result, tt.expected)
		}
	}
}

func TestMaskedStringJSON(t *testing.T) {
	// Test JSON marshaling and unmarshaling
	original := "sensitive-data"
	ms := NewMaskedString(original)
	// NewMaskedString picks a random mask length, so fix it for a predictable result.
	ms.Config.ObfuscatedLength = 4

	// Marshaling writes the masked value, never the original
	marshalledBytes, err := json.Marshal(ms)
	assert.NoError(t, err, "unexpected error marshaling MaskedString: %v", err)
	assert.Equal(t, "\"****\"", string(marshalledBytes), "expected masked JSON output, got %s", string(marshalledBytes))

	jsonData := []byte("\"sensitive-data\"")

	// Unmarshaling keeps the original value
	var newMS MaskedString
	err = json.Unmarshal(jsonData, &newMS)
	if err != nil {
		t.Errorf("unexpected error unmarshaling MaskedString: %v", err)
	}

	unmasked := newMS.UnmaskedString()
	assert.Equal(t, original, unmasked)
}

func TestNewMaskedStringIsNeverEmpty(t *testing.T) {
	// The length is random, so try each input enough times to cover its range.
	for _, str := range []string{"", "a", "ab", "sensitive-data"} {
		for range 500 {
			assert.NotEmpty(t, NewMaskedString(str).String(), "masked %q", str)
		}
	}
}

func TestMaskedStringShownCharactersExceedObfuscatedLength(t *testing.T) {
	m := NewMaskedString("abcdefghij")
	m.Config = MaskedConfig{PrefixCount: 3, SuffixCount: 3, ObfuscateLength: true, ObfuscatedLength: 4}
	assert.Equal(t, "****", m.String())

	m.Config.MinMask = 2
	assert.Equal(t, "****", m.String())
}

func TestMaskedStringUnmarshalTextConfig(t *testing.T) {
	t.Run("obfuscates the length", func(t *testing.T) {
		var m MaskedString
		assert.NoError(t, m.UnmarshalText([]byte("hunter2")))
		assert.True(t, m.Config.ObfuscateLength)
		assert.NotZero(t, m.Config.ObfuscatedLength)
	})

	t.Run("keeps an existing config", func(t *testing.T) {
		m := MaskedString{Config: MaskedConfig{PrefixCount: 1}}
		assert.NoError(t, m.UnmarshalText([]byte("hunter2")))
		assert.Equal(t, "h******", m.String())
	})

	t.Run("empty stays empty", func(t *testing.T) {
		var m MaskedString
		assert.NoError(t, m.UnmarshalText(nil))
		assert.Empty(t, m.String())
	})
}

func TestMaskedString(t *testing.T) {
	tests := []struct {
		name     string
		cfg      MaskedConfig
		str      string
		expected string
	}{
		{
			name:     "empty",
			cfg:      MaskedConfig{},
			str:      "test",
			expected: "****",
		},
		{
			name: "custom mask",
			cfg: MaskedConfig{
				Mask: "X",
			},
			str:      "test",
			expected: "XXXX",
		},
		{
			name: "prefix",
			cfg: MaskedConfig{
				PrefixCount: 1,
			},
			str:      "test",
			expected: "t***",
		},
		{
			name: "suffix",
			cfg: MaskedConfig{
				SuffixCount: 1,
			},
			str:      "test",
			expected: "***t",
		},
		{
			name: "prefix and suffix",
			cfg: MaskedConfig{
				PrefixCount: 1,
				SuffixCount: 1,
			},
			str:      "test",
			expected: "t**t",
		},
		{
			name: "prefix and suffix and mask",
			cfg: MaskedConfig{
				PrefixCount: 1,
				SuffixCount: 1,
				Mask:        "X",
			},
			str:      "test",
			expected: "tXXt",
		},
		{
			name: "prefix and suffix and mask",
			cfg: MaskedConfig{
				PrefixCount: 1,
				SuffixCount: 2,
				Mask:        "X",
			},
			str:      "test",
			expected: "tXst",
		},
		{
			name: "prefix and suffix and mask",
			cfg: MaskedConfig{
				PrefixCount: 2,
				SuffixCount: 2,
				Mask:        "X",
			},
			str:      "test",
			expected: "XXXX",
		},
		{
			name: "prefix and suffix and mask",
			cfg: MaskedConfig{
				PrefixCount: 5,
				SuffixCount: 5,
				Mask:        "X",
			},
			str:      "test",
			expected: "XXXX",
		},
		{
			name: "prefix and suffix and mask",
			cfg: MaskedConfig{
				PrefixCount: 1,
				SuffixCount: 2,
				MinMask:     2,
				Mask:        "X",
			},
			str:      "test",
			expected: "XXXX",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewMaskedString(tt.str)
			s.Config = tt.cfg
			if s.String() != tt.expected {
				t.Errorf("expected '%s' got '%s'", tt.expected, s.String())
			}
			if fmt.Sprintf("%v", s) != tt.expected {
				t.Errorf("expected '%s' got '%s'", tt.expected, s)
			}
			if s.UnmaskedString() != tt.str {
				t.Errorf("expected '%s' got '%s'", tt.str, s.UnmaskedString())
			}
		})
	}
}

func TestMaskedStringWithObfuscatedLength(t *testing.T) {
	tests := []struct {
		name     string
		cfg      MaskedConfig
		str      string
		expected string
	}{
		{
			name: "less than string length",
			cfg: MaskedConfig{
				ObfuscateLength:  true,
				ObfuscatedLength: 3,
			},
			str:      "test",
			expected: "***",
		},
		{
			name: "equal to string length",
			cfg: MaskedConfig{
				ObfuscateLength:  true,
				ObfuscatedLength: 4,
			},
			str:      "test",
			expected: "****",
		},
		{
			name: "greater than string length",
			cfg: MaskedConfig{
				ObfuscateLength:  true,
				ObfuscatedLength: 8,
			},
			str:      "test",
			expected: "********",
		},
		{
			name: "greater than string length with PrefixCount",
			cfg: MaskedConfig{
				PrefixCount:      2,
				ObfuscateLength:  true,
				ObfuscatedLength: 8,
			},
			str:      "test",
			expected: "te******",
		},
		{
			name: "greater than string length with PrefixCount and SuffixCount",
			cfg: MaskedConfig{
				PrefixCount:      1,
				SuffixCount:      1,
				ObfuscateLength:  true,
				ObfuscatedLength: 8,
			},
			str:      "test",
			expected: "t******t",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewMaskedString(tt.str)
			s.Config = tt.cfg
			if s.String() != tt.expected {
				t.Errorf("expected '%s' got '%s'", tt.expected, s.String())
			}
			if fmt.Sprintf("%v", s) != tt.expected {
				t.Errorf("expected '%s' got '%s'", tt.expected, s)
			}
			if s.UnmaskedString() != tt.str {
				t.Errorf("expected '%s' got '%s'", tt.str, s.UnmaskedString())
			}
		})
	}
}
