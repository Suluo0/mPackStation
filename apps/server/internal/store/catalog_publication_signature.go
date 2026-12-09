package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"reflect"
	"strconv"

	"mpackstation/internal/workgate"
)

// catalogPublicationSignature captures every catalog field except the build
// clock. Stream fields and original bytes so hashing never normalizes JSON or
// serializes the entire pack into a second buffer. Source/config/resolver/query fingerprints
// are checked separately inside the publication transaction.
func catalogPublicationSignature(ctx context.Context, catalog Catalog) (string, error) {
	hash := sha256.New()
	writeText := func(text string) error {
		if _, err := io.WriteString(hash, strconv.Itoa(len(text))+":"); err != nil {
			return err
		}
		_, err := io.WriteString(hash, text)
		return err
	}
	var writeValue func(reflect.Value) error
	writeValue = func(value reflect.Value) error {
		if err := workgate.Checkpoint(ctx); err != nil {
			return err
		}
		if err := writeText(value.Type().String()); err != nil {
			return err
		}
		switch value.Kind() {
		case reflect.String:
			// JSON encoding replaces invalid UTF-8; raw text must stay distinct
			// so reuse cannot bypass the writer's existing UTF-8 validation.
			return writeText(value.String())
		case reflect.Bool:
			return writeText(strconv.FormatBool(value.Bool()))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return writeText(strconv.FormatInt(value.Int(), 10))
		case reflect.Slice:
			if err := writeText(strconv.Itoa(value.Len())); err != nil {
				return err
			}
			if value.Type().Elem().Kind() == reflect.Uint8 {
				// Preserve RawMessage whitespace/escapes and icon bytes exactly.
				// Body revisions describe original bytes, not equivalent JSON.
				_, err := hash.Write(value.Bytes())
				return err
			}
			for i := 0; i < value.Len(); i++ {
				if err := writeValue(value.Index(i)); err != nil {
					return err
				}
			}
			return nil
		case reflect.Struct:
			for i := 0; i < value.NumField(); i++ {
				if err := writeText(value.Type().Field(i).Name); err != nil {
					return err
				}
				if err := writeValue(value.Field(i)); err != nil {
					return err
				}
			}
			return nil
		default:
			return fmt.Errorf("unsupported catalog fingerprint field %s: %w", value.Type(), ErrInvalidArgument)
		}
	}
	// A new publisher policy gets one full validation/publication before reuse.
	// Existing generations stay readable; subsequent identical output reuses v4.
	// v4 validates the dependency-grouped publisher with a fresh generation.
	if err := writeText("catalog-publication-v4"); err != nil {
		return "", err
	}
	value := reflect.ValueOf(catalog)
	typeOf := value.Type()
	for i := 0; i < value.NumField(); i++ {
		name := typeOf.Field(i).Name
		if name == "BuiltAt" {
			continue
		}
		if err := workgate.Checkpoint(ctx); err != nil {
			return "", err
		}
		if err := writeText(name); err != nil {
			return "", err
		}
		if err := writeValue(value.Field(i)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
