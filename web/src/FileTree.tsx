import axios from "axios";
import { useEffect, useState, useMemo } from "react";
import { useLoaderData, useNavigate } from "react-router-dom";
import { Album, AppCtx, customEncodeURI } from "./dto";
import { Tree, TreeNode } from "./components/ui/Tree";

function data2Tree(obj: object, parent: { title: string, key: string } | null): TreeNode {
  const p = parent ?? {
    title: '/',
    key: ''
  }
  return {
    title: p.title,
    key: p.key,
    children: Object.entries(obj)
      .map(([k, v]) => {
        if (v == null || Object.keys(v as object).length === 0) {
          return {
            title: k,
            key: p.key === '' ? encodeURIComponent(k) : (p.key + '/' + encodeURIComponent(k)),
            isLeaf: true
          }
        } else {
          return data2Tree(v, {
            title: k,
            key: p.key === '' ? encodeURIComponent(k) : (p.key + '/' + encodeURIComponent(k))
          })
        }
      })
  }
}

export default function FileTree() {
  const album = (useLoaderData() as AppCtx<Album>).data;
  const [tree, setTree] = useState({ key: "", title: "" } as TreeNode);
  const [expanded, setExpanded] = useState<string[]>([]);
  const [collapsedKeys, setCollapsedKeys] = useState<string[]>([]);

  // Compute required keys synchronously based on current album path
  const requiredKeys = useMemo(() => {
    return album.path.parents().map(it => customEncodeURI(it.path)).reverse().concat(customEncodeURI(album.path.path))
  }, [album.path]);

  // Effective expanded keys = user expanded + required keys (computed synchronously)
  const effectiveExpanded = useMemo(() => {
    const combined = new Set([...expanded, ...requiredKeys])
    return Array.from(combined).filter(key => !collapsedKeys.includes(key))
  }, [expanded, requiredKeys, collapsedKeys]);

  const selected = customEncodeURI(album.path.path);

  useEffect(() => {
    console.log("fetch tree")
    axios.get(`/api/tree`)
      .then(res => {
        const dataTree = data2Tree(res.data, null);
        setTree(dataTree)
      })
  }, [])

  const navigate = useNavigate();
  if (!tree.title) {
    return <div className="p-4 text-center text-xs text-fg-3">Loading...</div>
  }

  return <Tree
    ariaLabel="Library folders"
    expandedKeys={effectiveExpanded}
    selectedKeys={[selected]}
    onSelect={(k, node) => {
      console.log(k, node);
      if (node.isLeaf) {
        navigate(`/${node.key}?mode=image`)
      } else {
        // If clicking on the currently selected node, just toggle expand/collapse
        if (node.key === selected) {
          if (effectiveExpanded.includes(node.key)) {
            setCollapsedKeys(prev => prev.includes(node.key) ? prev : [...prev, node.key])
            setExpanded(expanded.filter(key => key !== node.key))
          } else {
            setCollapsedKeys(prev => prev.filter(key => key !== node.key))
            setExpanded(expanded.includes(node.key) ? expanded : [...expanded, node.key])
          }
          return
        }

        // For other non-leaf nodes: ensure it's expanded, then navigate.
        // From `expanded`, not `prev`: Tree calls onExpand first with every open key, and keeping
        // those would leave each folder visited open for good.
        setExpanded(expanded.includes(node.key) ? expanded : [...expanded, node.key])
        setCollapsedKeys(prev => prev.filter(key => key !== node.key))
        navigate(`/${node.key}?mode=album`)
      }
    }}
    onExpand={function (e) {
      const nextExpanded = e.map(k => String(k))
      const nextExpandedSet = new Set(nextExpanded)
      setExpanded(nextExpanded)
      setCollapsedKeys(prev => {
        const updated = prev.filter(key => !nextExpandedSet.has(key))
        for (const key of requiredKeys) {
          if (!nextExpandedSet.has(key) && !updated.includes(key)) {
            updated.push(key)
          }
        }
        return updated
      })
    }}
    treeData={tree.children || []}
  />
}
