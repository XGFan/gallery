package core

import (
	"encoding/json"
	"fmt"
	"testing"
)

// unsizedVideo is the case that broke ToTree: ffprobe never produced a size, so
// Cover() falls through and reports the directory as having nothing.
func unsizedVideo(name string) VideoNode {
	return VideoNode{Node: Node{Name: name, Path: name}}
}

func dir(name string, build func(*TraverseNode)) *TraverseNode {
	node := &TraverseNode{
		Node:        Node{Name: name, Path: name},
		Directories: make(map[string]*TraverseNode),
	}
	if build != nil {
		build(node)
	}
	return node
}

func TestToTree_KeepsVideoOnlyDirectoriesWithoutAProbedSize(t *testing.T) {
	clips := dir("clips", func(n *TraverseNode) {
		n.Videos = []VideoNode{unsizedVideo("clips/a.mp4")}
	})
	root := dir("", func(n *TraverseNode) {
		n.Directories["clips"] = clips
	})

	if !clips.Cover().IsEmpty() {
		t.Fatal("precondition: an unsized video should yield no cover")
	}
	tree := root.ToTree()
	if _, ok := tree["clips"]; !ok {
		t.Fatalf("a directory full of clips must stay reachable in the tree, got %v", tree)
	}
}

func TestToTree_DropsDirectoriesWithNoMediaAnywhere(t *testing.T) {
	empty := dir("junk", func(n *TraverseNode) {
		n.Others = []Node{{Name: "notes.txt", Path: "junk/notes.txt"}}
		n.Directories["deeper"] = dir("junk/deeper", nil)
	})
	root := dir("", func(n *TraverseNode) {
		n.Directories["junk"] = empty
	})

	if _, ok := root.ToTree()["junk"]; ok {
		t.Fatal("a subtree with no media at all is not part of the library")
	}
}

// The invariant the native client's view switcher rests on: a node has children
// in the tree exactly when Album would list something beneath it. If these two
// ever disagree, the switcher hides views that have content. See docs/adr/0007.
func TestToTreeAndAlbumAgreeOnWhatIsBeneathANode(t *testing.T) {
	root := dir("", func(n *TraverseNode) {
		n.Directories["photos"] = dir("photos", func(p *TraverseNode) {
			p.Images = []ImageNode{sampleImage("photos/a.jpg")}
		})
		n.Directories["clips"] = dir("clips", func(c *TraverseNode) {
			c.Videos = []VideoNode{unsizedVideo("clips/a.mp4")}
		})
		n.Directories["nested"] = dir("nested", func(v *TraverseNode) {
			v.Directories["inner"] = dir("nested/inner", func(i *TraverseNode) {
				i.Images = []ImageNode{sampleImage("nested/inner/a.jpg")}
			})
		})
		n.Directories["junk"] = dir("junk", nil)
	})

	tree := root.ToTree()
	for name, node := range root.Directories {
		subtree, inTree := tree[name]
		albums := node.Album()

		if !inTree {
			if len(albums) > 0 {
				t.Fatalf("%s is missing from the tree but Album lists %d entries", name, len(albums))
			}
			continue
		}
		hasChildren := len(subtree.(map[string]interface{})) > 0
		if hasChildren != (len(albums) > 0) {
			t.Fatalf(
				"%s: tree says hasChildren=%v but Album returned %d entries",
				name, hasChildren, len(albums),
			)
		}
	}
}

func buildDeepChain(depth int) *TraverseNode {
	root := &TraverseNode{Directories: make(map[string]*TraverseNode, 1)}
	cur := root
	curPath := ""
	for d := 0; d < depth; d++ {
		name := fmt.Sprintf("d-%03d", d)
		nextPath := joinPath(curPath, name)
		next := &TraverseNode{
			Node:        Node{Name: name, Path: nextPath},
			Directories: make(map[string]*TraverseNode, 1),
		}
		cur.Directories[name] = next
		cur = next
		curPath = nextPath
	}
	cur.Images = []ImageNode{sampleImage(curPath + "/leaf.jpg")}
	return root
}

func TestToTree_EmptyRootReturnsNonNilEmptyMap(t *testing.T) {
	root := dir("", nil)
	tree := root.ToTree()
	if tree == nil {
		t.Fatal("expected non-nil map for empty root, got nil")
	}
	if len(tree) != 0 {
		t.Fatalf("expected empty map for empty root, got %v", tree)
	}
	data, err := json.Marshal(tree)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if string(data) != "{}" {
		t.Fatalf("expected JSON {}, got %s", string(data))
	}
}

func TestToTree_DeepChainPreservesFullPath(t *testing.T) {
	const depth = 200
	root := buildDeepChain(depth)

	cur := root.ToTree()
	for d := 0; d < depth; d++ {
		name := fmt.Sprintf("d-%03d", d)
		next, ok := cur[name]
		if !ok {
			t.Fatalf("missing level %d (%s) in tree", d, name)
		}
		m, ok := next.(map[string]interface{})
		if !ok || m == nil {
			t.Fatalf("level %d (%s) is not a non-nil map: %#v", d, name, next)
		}
		cur = m
	}
	if len(cur) != 0 {
		t.Fatalf("expected empty leaf map at depth %d, got %v", depth, cur)
	}
}

func TestToTree_SparseEmptySiblingsPruned(t *testing.T) {
	root := dir("", func(n *TraverseNode) {
		for i := 0; i < 50; i++ {
			emptyName := fmt.Sprintf("empty-%02d", i)
			n.Directories[emptyName] = dir(emptyName, func(e *TraverseNode) {
				e.Directories["nested-empty"] = dir(emptyName+"/nested-empty", nil)
			})
		}
		n.Directories["keeper"] = dir("keeper", func(k *TraverseNode) {
			k.Directories["leaf"] = dir("leaf", func(l *TraverseNode) {
				l.Images = []ImageNode{sampleImage("keeper/leaf/a.jpg")}
			})
			k.Directories["empty-child"] = dir("empty-child", nil)
		})
	})

	tree := root.ToTree()
	if len(tree) != 1 {
		t.Fatalf("expected only 1 top-level entry, got %d: %v", len(tree), tree)
	}
	keeper, ok := tree["keeper"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing keeper branch: %v", tree)
	}
	if len(keeper) != 1 {
		t.Fatalf("expected only leaf under keeper, got %v", keeper)
	}
	leaf, ok := keeper["leaf"].(map[string]interface{})
	if !ok || leaf == nil || len(leaf) != 0 {
		t.Fatalf("expected non-nil empty map for leaf, got %#v", keeper["leaf"])
	}
}

func TestToTree_VideoOnlyWithEmptySubdirsRemainsEmptyMap(t *testing.T) {
	root := dir("", func(n *TraverseNode) {
		n.Directories["clips"] = dir("clips", func(c *TraverseNode) {
			c.Videos = []VideoNode{unsizedVideo("clips/a.mp4")}
			c.Directories["empty-a"] = dir("clips/empty-a", nil)
			c.Directories["empty-b"] = dir("clips/empty-b", func(e *TraverseNode) {
				e.Directories["deeper"] = dir("clips/empty-b/deeper", nil)
			})
		})
	})

	tree := root.ToTree()
	raw, ok := tree["clips"]
	if !ok {
		t.Fatalf("expected clips to remain in tree, got %v", tree)
	}
	clipsMap, ok := raw.(map[string]interface{})
	if !ok || clipsMap == nil {
		t.Fatalf("expected non-nil map for clips, got %#v", raw)
	}
	if len(clipsMap) != 0 {
		t.Fatalf("expected empty subdirs under clips to be pruned, got %v", clipsMap)
	}
}

func BenchmarkToTree(b *testing.B) {
	b.Run("SyntheticTree", func(b *testing.B) {
		root := buildSyntheticTree()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			tree := root.ToTree()
			if len(tree) != 11 {
				b.Fatalf("unexpected top-level count: %d", len(tree))
			}
		}
	})

	b.Run("DeepChain200", func(b *testing.B) {
		root := buildDeepChain(200)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			tree := root.ToTree()
			if len(tree) != 1 {
				b.Fatalf("unexpected top-level count: %d", len(tree))
			}
		}
	})
}
