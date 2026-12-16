package util

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type embeddedSecret struct {
	Embedded MaskedString `json:"embedded" yaml:"embedded"`
}

type secretConfig struct {
	embeddedSecret `yaml:",inline"`

	Name   string                  `json:"name" yaml:"name"`
	Token  MaskedString            `json:"token" yaml:"token"`
	Ptr    *MaskedString           `json:"ptr" yaml:"ptr"`
	List   []MaskedString          `json:"list" yaml:"list"`
	Array  [1]MaskedString         `json:"array" yaml:"array"`
	ByName map[string]MaskedString `json:"by_name" yaml:"by_name"`
	Nested *struct {
		Token MaskedString `json:"token" yaml:"token"`
	} `json:"nested" yaml:"nested"`
}

const secretJSON = `{"embedded":"s0","name":"n","token":"s1","ptr":"s2","list":["s3"],` +
	`"array":["s4"],"by_name":{"a":"s5"},"nested":{"token":"s6"}}`

func loadSecretConfig(t *testing.T) *secretConfig {
	t.Helper()

	var c secretConfig
	require.NoError(t, json.Unmarshal([]byte(secretJSON), &c))
	return &c
}

func TestUnmasked(t *testing.T) {
	t.Run("reveals a copy only", func(t *testing.T) {
		c := loadSecretConfig(t)
		masked := func() string {
			data, err := json.Marshal(c)
			require.NoError(t, err)
			return string(data)
		}
		before := masked()

		data, err := json.Marshal(Unmasked(c))
		require.NoError(t, err)

		assert.JSONEq(t, secretJSON, string(data))
		assert.Equal(t, before, masked(), "the original still marshals masked")
		assert.NotContains(t, before, `"s`)
		assert.NotContains(t, fmt.Sprintf("%+v", Unmasked(c)), "s1")
	})

	t.Run("values in interfaces and as map keys", func(t *testing.T) {
		m := *NewMaskedString("key")
		data, err := json.Marshal(Unmasked(map[MaskedString]any{m: m}))
		require.NoError(t, err)
		assert.JSONEq(t, `{"key":"key"}`, string(data))
	})

	t.Run("cyclic value", func(t *testing.T) {
		type node struct {
			Next  *node
			Token MaskedString
		}
		n := &node{Token: *NewMaskedString("s")}
		n.Next = n

		out := Unmasked(n)

		assert.NotSame(t, n, out)
		assert.Same(t, out, out.Next)
		assert.True(t, out.Token.reveal)
		assert.False(t, n.Token.reveal)
	})

	t.Run("shares what holds no secret", func(t *testing.T) {
		c := &TestConfig{Name: "n"}
		assert.Same(t, c, Unmasked(c))
		assert.Nil(t, Unmasked[any](nil))
	})
}

func TestSaveStructToFileSecrets(t *testing.T) {
	for _, ext := range []string{".json", ".yaml"} {
		t.Run("round trip "+ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config"+ext)
			c := loadSecretConfig(t)

			require.NoError(t, SaveStructToFile(c, path))
			loaded, err := LoadStructFromFile[secretConfig](path)
			require.NoError(t, err)

			data, err := json.Marshal(Unmasked(loaded))
			require.NoError(t, err)
			assert.JSONEq(t, secretJSON, string(data))
			assert.False(t, c.Token.reveal)
		})
	}

	t.Run("empty secret stays empty", func(t *testing.T) {
		type config struct {
			Token *MaskedString `json:"token"`
		}
		path := filepath.Join(t.TempDir(), "config.json")
		require.NoError(t, WriteFileAtomic(path, nil, 0644))
		c := &config{Token: NewMaskedString("")}

		data, err := json.Marshal(Unmasked(c))
		require.NoError(t, err)
		assert.JSONEq(t, `{"token":""}`, string(data))

		require.NoError(t, SaveStructToFile(c, path))
		assertFile(t, path, "{\"token\":\"\"}\n", 0644)
	})

	t.Run("permissions are narrowed", func(t *testing.T) {
		for existing, want := range map[os.FileMode]os.FileMode{0644: 0600, 0400: 0400} {
			path := filepath.Join(t.TempDir(), "config.json")
			require.NoError(t, WriteFileAtomic(path, nil, existing))

			require.NoError(t, SaveStructToFile(loadSecretConfig(t), path))

			info, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, want, info.Mode().Perm())
		}
	})
}

func ExampleUnmasked() {
	config := struct {
		Token MaskedString `json:"token"`
	}{Token: *NewMaskedString("hunter2")}
	config.Token.Config.ObfuscatedLength = 4

	masked, _ := json.Marshal(config)
	unmasked, _ := json.Marshal(Unmasked(config))

	fmt.Println(string(masked))
	fmt.Println(string(unmasked))
	// Output:
	// {"token":"****"}
	// {"token":"hunter2"}
}
