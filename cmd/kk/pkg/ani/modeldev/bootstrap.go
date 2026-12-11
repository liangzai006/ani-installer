/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package modeldev

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

func ModelDevBootstrapReceipts(input io.Reader, output io.Writer) error {
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.NewDecoder(input).Decode(&list); err != nil {
		return fmt.Errorf("read ModelDev bootstrap resources: %w", err)
	}
	result := make([]map[string]string, 0, len(list.Items))
	for _, raw := range list.Items {
		obj, err := runtime.Decode(unstructured.UnstructuredJSONScheme, raw)
		if err != nil {
			return fmt.Errorf("decode ModelDev bootstrap resource: %w", err)
		}
		source, ok := obj.(*unstructured.Unstructured)
		if !ok {
			return fmt.Errorf("invalid ModelDev bootstrap resource")
		}
		copy := source.DeepCopy()
		copy.SetUID("")
		copy.SetResourceVersion("")
		copy.SetCreationTimestamp(metav1.Time{})
		delete(copy.Object, "status")
		metadata, _, _ := unstructured.NestedMap(copy.Object, "metadata")
		for _, key := range []string{"uid", "resourceVersion", "creationTimestamp", "managedFields", "generation"} {
			delete(metadata, key)
		}
		copy.Object["metadata"] = metadata
		canonical, err := json.Marshal(copy.Object)
		if err != nil {
			return fmt.Errorf("serialize ModelDev bootstrap resource: %w", err)
		}
		digest := sha256.Sum256(canonical)
		result = append(result, map[string]string{
			"kind": source.GetKind(), "name": source.GetName(),
			"uid": string(source.GetUID()), "sha256": hex.EncodeToString(digest[:]),
		})
	}
	return json.NewEncoder(output).Encode(result)
}
