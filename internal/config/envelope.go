package config

import (
	"bytes"
	"fmt"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const cloudHeader = "#cloud-config"

type envelope struct {
	notes                            *yaml.Node
	exclusive                        bool
	mediaSources                     map[string]string
	release, label                   string
	order                            map[string][]string
	key                              string
	source                           object
	cloud, ubuntu                    *js.Schema
	cloudRoot, preserveHeader, media bool
	comment                          string
}

func hasCloudHeader(raw []byte) bool {
	line, _, _ := bytes.Cut(raw, []byte("\n"))
	return string(bytes.TrimSuffix(line, []byte("\r"))) == cloudHeader
}

func unwrap(raw []byte, doc object, key string) (object, envelope, error) {
	media := !hasCloudHeader(raw)
	if key == "autoinstall" && media && doc[key] != nil {
		if len(doc) != 1 {
			return nil, envelope{}, fmt.Errorf("installation media requires autoinstall as the only root key")
		}
	} else if key == "" || media {
		return doc, envelope{}, nil
	}
	inner, ok := doc[key].(object)
	if !ok {
		return nil, envelope{}, fmt.Errorf("cloud-config requires a %s mapping", key)
	}
	return inner, envelope{key: key, source: doc, media: media}, nil
}

// Keep sibling cloud-init settings outside the Ubuntu form and mask them in previews.
func (e envelope) document(value any, preview bool) object {
	doc := object{}
	for key, v := range e.source {
		if preview {
			v = masked
		}
		doc[key] = v
	}
	doc[e.key] = value
	return doc
}

func (e envelope) serialize(value any, preview bool) ([]byte, error) {
	if e.key != "" {
		value = e.document(value, preview)
	}
	var doc yaml.Node
	if err := doc.Encode(value); err != nil {
		return nil, err
	}
	if !preview && e.notes != nil {
		copyNotes(e.notes, &doc)
	}
	orderNode(&doc, "", e.order)
	var buf bytes.Buffer
	if (e.key != "" && !e.media) || e.cloudRoot || e.preserveHeader {
		buf.WriteString(cloudHeader + "\n")
	}
	if e.comment != "" {
		buf.WriteString(schemaPrefix + e.comment + "\n")
	}
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
