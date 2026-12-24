import { cn } from "./cn"

interface SliderProps {
    min: number
    max: number
    value: number
    step?: number
    onChange: (value: number) => void
    className?: string
    id?: string
    "aria-label"?: string
    "aria-labelledby"?: string
}

export function Slider({
    min,
    max,
    value,
    step = 1,
    onChange,
    className,
    id,
    "aria-label": ariaLabel,
    "aria-labelledby": ariaLabelledBy,
}: SliderProps) {
    const percentage = ((value - min) / (max - min)) * 100

    return (
        <div className={cn("relative flex w-full touch-none select-none items-center", className)}>
            <input
                id={id}
                type="range"
                min={min}
                max={max}
                step={step}
                value={value}
                aria-label={ariaLabel}
                aria-labelledby={ariaLabelledBy}
                onChange={(e) => onChange(Number(e.target.value))}
                className="peer absolute h-full w-full opacity-0 cursor-pointer z-10"
            />
            <div className="relative h-2 w-full grow overflow-hidden rounded-full bg-fill-hover">
                <div
                    className="h-full bg-fg-2 transition-all"
                    style={{ width: `${percentage}%` }}
                />
            </div>
            <div
                className="block h-5 w-5 rounded-full border border-line-strong bg-white shadow-sm transition-colors peer-focus-visible:outline-hidden peer-focus-visible:ring-2 peer-focus-visible:ring-accent peer-focus-visible:ring-offset-2 peer-disabled:pointer-events-none peer-disabled:opacity-50"
                style={{
                    position: 'absolute',
                    left: `calc(${percentage}% - 10px)`
                }}
            />
        </div>
    )
}
