"use client";

import * as React from "react";
import { CheckIcon, CopyIcon } from "lucide-react";

import { cn } from "@/lib/utils";
import { Bubble, BubbleContent } from "@/components/optics/bubble";
import { Button, type ButtonProps } from "@/components/optics/button";
import { Message, MessageContent, MessageFooter, MessageHeader } from "@/components/optics/message";

export type AIMessageFrom = "user" | "assistant";

interface AIMessageContextValue {
	from: AIMessageFrom;
}

const AIMessageContext = React.createContext<AIMessageContextValue>({
	from: "assistant",
});

export interface AIMessageProps extends Omit<React.ComponentProps<typeof Message>, "align"> {
	from: AIMessageFrom;
	align?: "start" | "end";
}

function AIMessage({ from, align, className = "", ...props }: AIMessageProps) {
	const resolvedAlign = align ?? (from === "user" ? "end" : "start");

	return (
		<AIMessageContext.Provider value={{ from }}>
			<Message
				data-slot="ai-message"
				data-from={from}
				align={resolvedAlign}
				className={cn(className)}
				{...props}
			/>
		</AIMessageContext.Provider>
	);
}

export interface AIMessageContentProps extends React.ComponentProps<typeof MessageContent> {
	header?: React.ReactNode;
	bubbleVariant?: React.ComponentProps<typeof Bubble>["variant"];
}

function AIMessageContent({
	header,
	bubbleVariant = "muted",
	className = "",
	children,
	...props
}: AIMessageContentProps) {
	const { from } = React.useContext(AIMessageContext);

	return (
		<MessageContent data-slot="ai-message-content" className={cn("gap-2", className)} {...props}>
			{header !== undefined && (
				<MessageHeader className={from === "assistant" ? "px-0" : undefined}>
					{header}
				</MessageHeader>
			)}
			{from === "user" ? (
				<Bubble align="end" variant={bubbleVariant}>
					<BubbleContent>{children}</BubbleContent>
				</Bubble>
			) : (
				children
			)}
		</MessageContent>
	);
}

export type AIMessageActionsProps = React.ComponentProps<typeof MessageFooter>;

function AIMessageActions({ className = "", ...props }: AIMessageActionsProps) {
	const { from } = React.useContext(AIMessageContext);

	return (
		<MessageFooter
			data-slot="ai-message-actions"
			className={cn("gap-1", from === "assistant" && "px-0", className)}
			{...props}
		/>
	);
}

export interface AIMessageActionProps extends ButtonProps {
	tooltip?: string;
	label?: string;
}

function AIMessageAction({
	tooltip,
	label,
	variant = "ghost",
	size = "icon-sm",
	type = "button",
	className = "",
	children,
	...props
}: AIMessageActionProps) {
	const resolvedTooltip = tooltip ?? label;
	const ariaLabel = props["aria-label"] ?? label ?? tooltip;

	return (
		<Button
			data-slot="ai-message-action"
			type={type}
			variant={variant}
			size={size}
			title={resolvedTooltip}
			aria-label={ariaLabel}
			className={className}
			{...props}
		>
			{children}
		</Button>
	);
}

export interface AIMessageCopyButtonProps extends Omit<
	AIMessageActionProps,
	"value" | "onCopy" | "onError"
> {
	value: string;
	timeout?: number;
	onCopy?: () => void;
	onError?: (error: Error) => void;
}

function AIMessageCopyButton({
	value,
	timeout = 2000,
	onCopy,
	onError,
	onClick,
	tooltip,
	label,
	children,
	...props
}: AIMessageCopyButtonProps) {
	const [copied, setCopied] = React.useState(false);

	React.useEffect(() => {
		if (!copied) {
			return;
		}
		const timer = setTimeout(() => setCopied(false), timeout);
		return () => clearTimeout(timer);
	}, [copied, timeout]);

	const handleClick: NonNullable<AIMessageCopyButtonProps["onClick"]> = async (event) => {
		onClick?.(event);
		if (event.defaultPrevented || typeof window === "undefined" || !value) {
			return;
		}
		try {
			await navigator.clipboard.writeText(value);
			setCopied(true);
			onCopy?.();
		} catch (error) {
			onError?.(error instanceof Error ? error : new Error(String(error)));
		}
	};

	const resolvedLabel = copied ? "Copied" : (label ?? tooltip ?? "Copy");
	const resolvedTooltip = copied ? "Copied" : (tooltip ?? label ?? "Copy");

	return (
		<AIMessageAction
			data-slot="ai-message-copy-button"
			tooltip={resolvedTooltip}
			label={resolvedLabel}
			onClick={handleClick}
			{...props}
		>
			{children ?? (copied ? <CheckIcon /> : <CopyIcon />)}
		</AIMessageAction>
	);
}

AIMessage.displayName = "AIMessage";
AIMessageContent.displayName = "AIMessageContent";
AIMessageActions.displayName = "AIMessageActions";
AIMessageAction.displayName = "AIMessageAction";
AIMessageCopyButton.displayName = "AIMessageCopyButton";

export {
	AIMessage,
	AIMessageContent,
	AIMessageActions,
	AIMessageAction,
	AIMessageCopyButton,
};
