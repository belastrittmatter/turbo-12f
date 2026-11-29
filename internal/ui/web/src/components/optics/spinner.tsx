import type * as React from "react";
import { cn } from "@/lib/utils";

export interface SpinnerProps extends React.ComponentProps<"div"> {
	size?: string;
}

export function Spinner({ size = "size-6", className, ...props }: SpinnerProps) {
	const bars = Array<number>(12).fill(0);

	return (
		<div aria-hidden className={cn(size, className)} {...props}>
			<div className={cn("relative top-1/2 left-1/2 h-[inherit] w-[inherit]")}>
				{bars.map((_, i) => (
					<div
						key={`spinner-bar-${String(i)}`}
						className="-left-[10%] -top-[3.9%] absolute h-[8%] w-[24%] animate-spinner rounded-md bg-foreground"
						style={{
							animationDelay: `-${1.3 - i * 0.1}s`,
							transform: `rotate(${30 * i}deg) translate(146%)`,
						}}
					/>
				))}
			</div>
		</div>
	);
}

Spinner.displayName = "Spinner";
