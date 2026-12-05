package core

import (
	"fmt"
	"testing"
)

func TestFind_ReadOnly(t *testing.T) {
	root := dir("", func(n *TraverseNode) {
		n.Directories["a"] = dir("a", func(a *TraverseNode) {
			a.Directories["b"] = dir("a/b", nil)
		})
	})

	if got, ok := root.Find(""); !ok || got != root {
		t.Fatalf("Find(\"\") = (%v, %v), want (root, true)", got, ok)
	}
	if got, ok := root.Find("/"); !ok || got != root {
		t.Fatalf("Find(\"/\") = (%v, %v), want (root, true)", got, ok)
	}
	if got, ok := root.Find("a/b"); !ok || got.Path != "a/b" {
		t.Fatalf("Find(\"a/b\") = (%v, %v), want (a/b, true)", got, ok)
	}
	if got, ok := root.Find("a/missing/deep"); ok || got != nil {
		t.Fatalf("Find(\"a/missing/deep\") = (%v, %v), want (nil, false)", got, ok)
	}
	if _, created := root.Directories["a"].Directories["missing"]; created {
		t.Fatal("Find must not create missing nodes in the tree")
	}
}

func TestCounts_AllFolderShapes(t *testing.T) {
	emptyDir := dir("empty", func(n *TraverseNode) {
		n.Others = []Node{{Name: "readme.txt", Path: "empty/readme.txt"}}
		n.Directories["sub"] = dir("empty/sub", nil)
	})
	leafAlbum := dir("leaf", func(n *TraverseNode) {
		n.Images = []ImageNode{sampleImage("leaf/1.jpg"), sampleImage("leaf/2.jpg")}
		n.Videos = []VideoNode{sampleVideo("leaf/v.mp4", 5)}
	})
	childAlbum := dir("mixed/child", func(n *TraverseNode) {
		n.Images = []ImageNode{sampleImage("mixed/child/1.jpg")}
		n.Videos = []VideoNode{sampleVideo("mixed/child/v.mp4", 3), sampleVideo("mixed/child/v2.mp4", 4)}
	})
	mixedFolder := dir("mixed", func(n *TraverseNode) {
		n.Images = []ImageNode{sampleImage("mixed/own.jpg")}
		n.Directories["child"] = childAlbum
	})
	container := dir("container", func(n *TraverseNode) {
		n.Directories["leaf"] = leafAlbum
		n.Directories["mixed"] = mixedFolder
		n.Directories["empty"] = emptyDir
	})

	cases := []struct {
		name string
		node *TraverseNode
		want Counts
	}{
		{"empty directory", emptyDir, Counts{Albums: 0, Images: 0, Videos: 0}},
		{"leaf album", leafAlbum, Counts{Albums: 0, Images: 2, Videos: 1}},
		// Mixed folder excludes itself from Albums, but includes its own media.
		{"mixed folder", mixedFolder, Counts{Albums: 1, Images: 2, Videos: 2}},
		// Pure container counts leafAlbum, mixedFolder, and childAlbum (3 albums).
		{"pure container", container, Counts{Albums: 3, Images: 4, Videos: 3}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.node.Counts(); got != tc.want {
				t.Fatalf("Counts() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFolders_SortFilterCountsAndCovers(t *testing.T) {
	root := dir("", func(n *TraverseNode) {
		n.Directories["zebra"] = dir("zebra", func(z *TraverseNode) {
			z.Images = []ImageNode{sampleImage("zebra/0.jpg"), sampleImage("zebra/1.jpg")}
			z.CoverIndex = 1
		})
		n.Directories["alpha"] = dir("alpha", func(a *TraverseNode) {
			a.Directories["nested"] = dir("alpha/nested", func(inner *TraverseNode) {
				inner.Images = []ImageNode{sampleImage("alpha/nested/pic.jpg")}
			})
		})
		n.Directories["clips"] = dir("clips", func(c *TraverseNode) {
			c.Videos = []VideoNode{sampleVideo("clips/v.mp4", 8)}
		})
		n.Directories["unsized"] = dir("unsized", func(u *TraverseNode) {
			u.Videos = []VideoNode{unsizedVideo("unsized/raw.mp4")}
		})
		n.Directories["barren"] = dir("barren", func(b *TraverseNode) {
			b.Others = []Node{{Name: "note.txt", Path: "barren/note.txt"}}
			b.Directories["empty"] = dir("barren/empty", nil)
		})
	})

	resp := root.Folders()

	wantRootCounts := Counts{Albums: 4, Images: 3, Videos: 2}
	if resp.Counts != wantRootCounts {
		t.Fatalf("root counts = %+v, want %+v", resp.Counts, wantRootCounts)
	}

	wantOrder := []string{"alpha", "clips", "unsized", "zebra"}
	if len(resp.Folders) != len(wantOrder) {
		t.Fatalf("got %d folders, want %d: %+v", len(resp.Folders), len(wantOrder), resp.Folders)
	}
	for i, wantName := range wantOrder {
		if resp.Folders[i].Name != wantName {
			t.Fatalf("folder[%d].Name = %q, want %q", i, resp.Folders[i].Name, wantName)
		}
		if resp.Folders[i].Path != wantName {
			t.Fatalf("folder[%d].Path = %q, want %q", i, resp.Folders[i].Path, wantName)
		}
		if resp.Folders[i].Counts == nil {
			t.Fatalf("folder[%d] (%s) missing Counts", i, wantName)
		}
	}

	// alpha: pure container falls back to descendant image as cover
	if resp.Folders[0].Cover.Path != "alpha/nested/pic.jpg" {
		t.Errorf("alpha cover = %q, want alpha/nested/pic.jpg", resp.Folders[0].Cover.Path)
	}
	if *resp.Folders[0].Counts != (Counts{Albums: 1, Images: 1, Videos: 0}) {
		t.Errorf("alpha counts = %+v, want {1 1 0}", *resp.Folders[0].Counts)
	}

	// clips: video with dimensions becomes cover
	if resp.Folders[1].Cover.Path != "clips/v.mp4" || resp.Folders[1].Cover.Width != 1920 {
		t.Errorf("clips cover = %+v, want clips/v.mp4 (1920x1080)", resp.Folders[1].Cover)
	}
	if *resp.Folders[1].Counts != (Counts{Albums: 0, Images: 0, Videos: 1}) {
		t.Errorf("clips counts = %+v, want {0 0 1}", *resp.Folders[1].Counts)
	}

	// unsized: included by media count even though Cover is empty
	if !resp.Folders[2].Cover.IsEmpty() {
		t.Errorf("unsized cover = %+v, want empty", resp.Folders[2].Cover)
	}
	if *resp.Folders[2].Counts != (Counts{Albums: 0, Images: 0, Videos: 1}) {
		t.Errorf("unsized counts = %+v, want {0 0 1}", *resp.Folders[2].Counts)
	}

	// zebra: honors CoverIndex
	if resp.Folders[3].Cover.Path != "zebra/1.jpg" {
		t.Errorf("zebra cover = %q, want zebra/1.jpg", resp.Folders[3].Cover.Path)
	}
	if *resp.Folders[3].Counts != (Counts{Albums: 0, Images: 2, Videos: 0}) {
		t.Errorf("zebra counts = %+v, want {0 2 0}", *resp.Folders[3].Counts)
	}

	// Leaf album returns an empty non-nil Folders slice.
	leafResp := root.Directories["zebra"].Folders()
	if leafResp.Folders == nil || len(leafResp.Folders) != 0 {
		t.Fatalf("leaf Folders = %#v, want empty non-nil slice", leafResp.Folders)
	}
}

func TestAlbum_PopulatesCounts(t *testing.T) {
	root := dir("", func(n *TraverseNode) {
		n.Directories["mixed"] = dir("mixed", func(m *TraverseNode) {
			m.Images = []ImageNode{sampleImage("mixed/a.jpg")}
			m.Directories["sub"] = dir("mixed/sub", func(s *TraverseNode) {
				s.Images = []ImageNode{sampleImage("mixed/sub/b.jpg"), sampleImage("mixed/sub/c.jpg")}
				s.Videos = []VideoNode{sampleVideo("mixed/sub/v.mp4", 2)}
			})
		})
		n.Directories["container"] = dir("container", func(c *TraverseNode) {
			c.Directories["videos"] = dir("container/videos", func(v *TraverseNode) {
				v.Videos = []VideoNode{sampleVideo("container/videos/1.mp4", 4)}
			})
		})
		n.Directories["empty"] = dir("empty", nil)
	})

	albums := root.Album()
	wantCounts := map[string]Counts{
		"mixed":            {Albums: 1, Images: 3, Videos: 1},
		"mixed/sub":        {Albums: 0, Images: 2, Videos: 1},
		"container/videos": {Albums: 0, Images: 0, Videos: 1},
	}

	if len(albums) != len(wantCounts) {
		t.Fatalf("got %d albums, want %d: %+v", len(albums), len(wantCounts), albums)
	}
	if root.Counts().Albums != len(albums) {
		t.Fatalf("root.Counts().Albums = %d, want %d", root.Counts().Albums, len(albums))
	}

	seen := make(map[string]bool, len(albums))
	for _, album := range albums {
		want, ok := wantCounts[album.Path]
		if !ok {
			t.Fatalf("unexpected album %q", album.Path)
		}
		if album.Counts == nil {
			t.Fatalf("album %q missing Counts", album.Path)
		}
		if *album.Counts != want {
			t.Errorf("album %q counts = %+v, want %+v", album.Path, *album.Counts, want)
		}
		seen[album.Path] = true
	}
	if len(seen) != len(wantCounts) {
		t.Fatalf("missing albums: got %v", seen)
	}
}

// buildSyntheticTree creates ~4,400 directories and 140,000 media items:
// a wide 3-level hierarchy (10 × 20 × 21 = 4,200 leaf albums, 4,410 dirs)
// plus a 20-level deep chain (4,430 dirs total).
func buildSyntheticTree() *TraverseNode {
	root := &TraverseNode{Directories: make(map[string]*TraverseNode, 11)}

	for c := 0; c < 10; c++ {
		catName := fmt.Sprintf("cat-%02d", c)
		cat := &TraverseNode{
			Node:        Node{Name: catName, Path: catName},
			Directories: make(map[string]*TraverseNode, 20),
		}
		root.Directories[catName] = cat

		for g := 0; g < 20; g++ {
			grpName := fmt.Sprintf("grp-%02d", g)
			grpPath := catName + "/" + grpName
			grp := &TraverseNode{
				Node:        Node{Name: grpName, Path: grpPath},
				Directories: make(map[string]*TraverseNode, 21),
			}
			cat.Directories[grpName] = grp

			for a := 0; a < 21; a++ {
				albName := fmt.Sprintf("alb-%02d", a)
				albPath := grpPath + "/" + albName
				imgs := make([]ImageNode, 32)
				for k := range imgs {
					imgs[k] = ImageNode{
						Node: Node{Name: "p.jpg", Path: albPath + "/p.jpg"},
						Size: Size{Width: 1200, Height: 800},
					}
				}
				vids := []VideoNode{{
					Node:        Node{Name: "v.mp4", Path: albPath + "/v.mp4"},
					Size:        Size{Width: 1920, Height: 1080},
					DurationSec: 10,
				}}
				grp.Directories[albName] = &TraverseNode{
					Node:   Node{Name: albName, Path: albPath},
					Images: imgs,
					Videos: vids,
				}
			}
		}
	}

	// Deep chain of 20 levels holding the remaining 1,400 media items.
	cur := root
	curPath := ""
	for d := 0; d < 20; d++ {
		name := fmt.Sprintf("deep-%02d", d)
		nextPath := joinPath(curPath, name)
		next := &TraverseNode{
			Node:        Node{Name: name, Path: nextPath},
			Directories: make(map[string]*TraverseNode, 1),
		}
		cur.Directories[name] = next
		cur = next
		curPath = nextPath
	}
	cur.Images = make([]ImageNode, 1400)
	for k := range cur.Images {
		cur.Images[k] = ImageNode{
			Node: Node{Name: "d.jpg", Path: curPath + "/d.jpg"},
			Size: Size{Width: 800, Height: 1200},
		}
	}

	return root
}

func BenchmarkFolders(b *testing.B) {
	root := buildSyntheticTree()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := root.Folders()
		if resp.Counts.Images+resp.Counts.Videos != 140000 {
			b.Fatalf("unexpected media count: %+v", resp.Counts)
		}
	}
}

func BenchmarkAlbum(b *testing.B) {
	root := buildSyntheticTree()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		albums := root.Album()
		if len(albums) != 4201 {
			b.Fatalf("unexpected album count: %d", len(albums))
		}
	}
}
