package datasource

import (
	model "engine/internal/sourceconn"
	"testing"
)

func TestRedisMetadataTreeAnnotations(t *testing.T) {
	nodes := redisMetadataTree(model.RedisMetadataResult{Names: []string{"key"}, Source: "cluster_scan", Truncated: true, NodesScanned: 2, NodesTotal: 2}, "Table", true)
	if len(nodes) != 1 || nodes[0]["metadata_source"] != "cluster_scan" || nodes[0]["truncated"] != true || nodes[0]["nodes_scanned"] != 2 || nodes[0]["nodes_total"] != 2 {
		t.Fatalf("metadata lost: %v", nodes)
	}
}
