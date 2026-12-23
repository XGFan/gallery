import React, { useEffect, useId, useMemo, useRef, useState } from "react"
import { cn } from "./cn"
import { Folder, File, FolderOpen } from "lucide-react"

export interface TreeNode {
    title: React.ReactNode
    key: string
    children?: TreeNode[]
    isLeaf?: boolean
}

interface TreeProps {
    treeData: TreeNode[]
    expandedKeys?: React.Key[]
    selectedKeys?: React.Key[]
    onExpand?: (expandedKeys: React.Key[]) => void
    onSelect?: (key: React.Key, node: TreeNode) => void
    className?: string
    ariaLabel?: string
}

interface VisibleTreeNode {
    key: string
    node: TreeNode
    parentKey: string | null
    isExpanded: boolean
    hasChildren: boolean
}

const EMPTY_KEYS: React.Key[] = []

export function Tree({
    treeData,
    expandedKeys = EMPTY_KEYS,
    selectedKeys = EMPTY_KEYS,
    onExpand,
    onSelect,
    className,
    ariaLabel,
}: TreeProps) {
    const treeId = useId()
    const treeRef = useRef<HTMLDivElement | null>(null)
    const itemRefs = useRef<Map<string, HTMLDivElement>>(new Map())
    const treeHadFocusRef = useRef(false)
    const [focusedKey, setFocusedKey] = useState<string | null>(null)

    // Convert keys to string for easier comparison
    const expKeys = useMemo(() => expandedKeys.map(String), [expandedKeys])
    const selKeys = useMemo(() => selectedKeys.map(String), [selectedKeys])
    const expKeySet = useMemo(() => new Set(expKeys), [expKeys])
    const selKeySet = useMemo(() => new Set(selKeys), [selKeys])

    const parentMap = useMemo(() => {
        const map = new Map<string, string | null>()
        const walk = (nodes: TreeNode[], parentKey: string | null) => {
            for (const node of nodes) {
                map.set(node.key, parentKey)
                if (node.children && node.children.length > 0) {
                    walk(node.children, node.key)
                }
            }
        }
        walk(treeData, null)
        return map
    }, [treeData])

    const visibleNodes = useMemo(() => {
        const list: VisibleTreeNode[] = []
        const walk = (nodes: TreeNode[], parentKey: string | null) => {
            for (const node of nodes) {
                const hasChildren = Boolean(node.children && node.children.length > 0)
                const isExpanded = expKeySet.has(node.key)
                list.push({
                    key: node.key,
                    node,
                    parentKey,
                    isExpanded,
                    hasChildren,
                })
                if (hasChildren && isExpanded) {
                    walk(node.children!, node.key)
                }
            }
        }
        walk(treeData, null)
        return list
    }, [treeData, expKeySet])

    const visibleKeySet = useMemo(() => new Set(visibleNodes.map((item) => item.key)), [visibleNodes])

    const activeKey = useMemo(() => {
        if (visibleNodes.length === 0) {
            return null
        }

        if (focusedKey !== null) {
            if (visibleKeySet.has(focusedKey)) {
                return focusedKey
            }
            let ancestor = parentMap.get(focusedKey) ?? null
            while (ancestor !== null) {
                if (visibleKeySet.has(ancestor)) {
                    return ancestor
                }
                ancestor = parentMap.get(ancestor) ?? null
            }
        }

        const firstVisibleSelected = selKeys.find((key) => visibleKeySet.has(key))
        if (firstVisibleSelected !== undefined) {
            return firstVisibleSelected
        }

        return visibleNodes[0].key
    }, [visibleNodes, focusedKey, visibleKeySet, parentMap, selKeys])

    useEffect(() => {
        if (focusedKey !== null && !visibleKeySet.has(focusedKey)) {
            setFocusedKey(activeKey)
            if (activeKey !== null && treeHadFocusRef.current && !treeRef.current?.contains(document.activeElement)) {
                itemRefs.current.get(activeKey)?.focus()
            }
        }
    }, [activeKey, focusedKey, visibleKeySet])

    const handleExpand = (key: string) => {
        if (!expKeySet.has(key)) {
            onExpand?.([...expKeys, key])
        }
    }

    const handleCollapse = (key: string) => {
        if (expKeySet.has(key)) {
            onExpand?.(expKeys.filter((k) => k !== key))
        }
    }

    const handleToggle = (key: string) => {
        const newExpanded = expKeySet.has(key)
            ? expKeys.filter((k) => k !== key)
            : [...expKeys, key]
        onExpand?.(newExpanded)
    }

    const focusNode = (key: string) => {
        setFocusedKey(key)
        itemRefs.current.get(key)?.focus()
    }

    const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>, node: TreeNode) => {
        if (e.target !== e.currentTarget) {
            return
        }

        const currentIndex = visibleNodes.findIndex((item) => item.key === node.key)
        if (currentIndex === -1) {
            return
        }

        const current = visibleNodes[currentIndex]

        switch (e.key) {
            case "ArrowDown": {
                e.preventDefault()
                e.stopPropagation()
                if (currentIndex < visibleNodes.length - 1) {
                    focusNode(visibleNodes[currentIndex + 1].key)
                }
                break
            }
            case "ArrowUp": {
                e.preventDefault()
                e.stopPropagation()
                if (currentIndex > 0) {
                    focusNode(visibleNodes[currentIndex - 1].key)
                }
                break
            }
            case "Home": {
                e.preventDefault()
                e.stopPropagation()
                if (visibleNodes.length > 0) {
                    focusNode(visibleNodes[0].key)
                }
                break
            }
            case "End": {
                e.preventDefault()
                e.stopPropagation()
                if (visibleNodes.length > 0) {
                    focusNode(visibleNodes[visibleNodes.length - 1].key)
                }
                break
            }
            case "ArrowRight": {
                e.preventDefault()
                e.stopPropagation()
                if (!node.isLeaf) {
                    if (!current.isExpanded) {
                        handleExpand(node.key)
                    } else if (current.hasChildren) {
                        focusNode(node.children![0].key)
                    }
                }
                break
            }
            case "ArrowLeft": {
                e.preventDefault()
                e.stopPropagation()
                if (!node.isLeaf && current.isExpanded) {
                    handleCollapse(node.key)
                } else if (current.parentKey !== null) {
                    focusNode(current.parentKey)
                }
                break
            }
            case "Enter":
            case " ": {
                e.preventDefault()
                e.stopPropagation()
                onSelect?.(node.key, node)
                break
            }
            default:
                break
        }
    }

    const renderNode = (node: TreeNode, level: number, index: number, setSize: number) => {
        const isExpanded = expKeySet.has(node.key)
        const isSelected = selKeySet.has(node.key)
        const hasChildren = Boolean(node.children && node.children.length > 0)
        const isFocusable = activeKey === node.key
        const labelId = `${treeId}-label-${encodeURIComponent(node.key)}`

        return (
            <div
                key={node.key}
                ref={(el) => {
                    if (el) {
                        itemRefs.current.set(node.key, el)
                    } else {
                        itemRefs.current.delete(node.key)
                    }
                }}
                role="treeitem"
                aria-selected={isSelected}
                aria-expanded={node.isLeaf ? undefined : isExpanded}
                aria-level={level + 1}
                aria-setsize={setSize}
                aria-posinset={index + 1}
                aria-labelledby={labelId}
                tabIndex={isFocusable ? 0 : -1}
                className="select-none text-sm text-fg focus:outline-hidden [&:focus-visible>*:first-child]:ring-2 [&:focus-visible>*:first-child]:ring-line-strong"
                onFocus={(e) => {
                    if (e.target !== e.currentTarget) {
                        return
                    }
                    treeHadFocusRef.current = true
                    setFocusedKey(node.key)
                }}
                onKeyDown={(e) => handleKeyDown(e, node)}
            >
                <div
                    className={cn(
                        "flex items-center py-2 px-2 rounded-ui-md cursor-pointer transition-colors duration-200",
                        isSelected ? "bg-fill-active text-fg font-medium" : "hover:bg-fill-hover",
                        "active:scale-[0.98]"
                    )}
                    style={{ paddingLeft: `${level * 1.5 + 0.5}rem` }}
                    onClick={(e) => {
                        e.stopPropagation()
                        setFocusedKey(node.key)
                        // If it's a folder, toggle expand
                        if (!node.isLeaf) {
                            handleToggle(node.key)
                        }
                        // Always fire select
                        onSelect?.(node.key, node)
                    }}
                >
                    <span className="mr-2 shrink-0 opacity-90 drop-shadow-xs" aria-hidden="true">
                        {node.isLeaf ? (
                            <File className="w-5 h-5 text-fg-2" strokeWidth={2} aria-hidden="true" />
                        ) : isExpanded ? (
                            <FolderOpen className="w-5 h-5 text-accent" strokeWidth={2} aria-hidden="true" />
                        ) : (
                            <Folder className="w-5 h-5 text-accent/80" strokeWidth={2} aria-hidden="true" />
                        )}
                    </span>
                    <span id={labelId} className="truncate">{node.title}</span>
                </div>
                {hasChildren && isExpanded && (
                    <div role="group" className="transform transition-all">
                        {node.children!.map((child, childIndex) =>
                            renderNode(child, level + 1, childIndex, node.children!.length)
                        )}
                    </div>
                )}
            </div>
        )
    }

    return (
        <div
            ref={treeRef}
            role="tree"
            aria-label={ariaLabel}
            className={cn("flex flex-col gap-[1px]", className)}
            onBlur={(e) => {
                if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
                    treeHadFocusRef.current = false
                }
            }}
        >
            {treeData.map((node, index) => renderNode(node, 0, index, treeData.length))}
        </div>
    )
}
