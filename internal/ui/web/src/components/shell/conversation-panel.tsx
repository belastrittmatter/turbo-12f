import { SidebarMenu } from "@/components/optics/sidebar"
import { ConversationMenu } from "@/components/shell/conversation-node"
import { BackHeader, DrillRow, NavLink, Panel } from "@/components/shell/nav-rows"
import type { SidebarConv } from "@/components/shell/sidebar-model"
import type { ConversationActions } from "@/lib/conversation-actions"
import { chatLink, conversationPath, evidenceLink, evidenceLinks, overviewLink, settingsLink, settingsLinks, signoffLink, type ConversationLink } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"

type Common = { conv: SidebarConv; pathname: string; onNavigate: () => void }

/** Whether the path is this page of the conversation, or lies under it. */
function onPage(pathname: string, id: string, link: ConversationLink): boolean {
  const to = conversationPath(id, link.path)
  return link.path === "" ? pathname === to : pathname === to || pathname.startsWith(`${to}/`)
}

/** A group of the conversation's pages (Evidence, Settings): the same rows as any panel, under a back header of their own. */
function PagesPanel({ title, links, conv, pathname, onBack, onNavigate }: Common & { title: string; links: ConversationLink[]; onBack: () => void }) {
  return (
    <Panel label={title}>
      <BackHeader title={title} name={title} onBack={onBack} />
      <SidebarMenu className="gap-0.5">
        {links.map((l) => (
          <NavLink key={l.path} collapsed={false} to={conversationPath(conv.id, l.path)} label={l.label} icon={l.icon} active={onPage(pathname, conv.id, l)} onNavigate={onNavigate} />
        ))}
      </SidebarMenu>
    </Panel>
  )
}

export function EvidencePanel(props: Common & { onBack: () => void }) {
  return <PagesPanel {...props} title="Evidence" links={evidenceLinks} />
}

export function ConversationSettingsPanel(props: Common & { onBack: () => void }) {
  return <PagesPanel {...props} title="Settings" links={settingsLinks} />
}

/**
 * One conversation: its title is the header (back to the list, menu on the right), its pages are rows. It is the same
 * for a draft project and a real one.
 */
export function ConversationPanel({
  conv,
  project,
  pathname,
  actions,
  onBack,
  onOpen,
  onNavigate,
}: Common & { project: string; actions: ConversationActions; onBack: () => void; onOpen: (panel: "evidence" | "settings") => void }) {
  const label = plainTitle(conv.title)
  const at = (l: ConversationLink) => conversationPath(conv.id, l.path)
  const row = { collapsed: false, onNavigate }
  const within = (prefix: string) => pathname === `/c/${conv.id}/${prefix}` || pathname.startsWith(`/c/${conv.id}/${prefix}/`)
  return (
    <Panel label="Conversation">
      <BackHeader title={<span className="truncate">{label}</span>} name={label} onBack={onBack} actions={<ConversationMenu conv={conv} project={project} actions={actions} />} />
      <SidebarMenu aria-label="Conversation pages" className="gap-0.5">
        <NavLink {...row} to={at(overviewLink)} label={overviewLink.label} icon={overviewLink.icon} active={onPage(pathname, conv.id, overviewLink)} />
        <NavLink {...row} to={at(chatLink)} label={chatLink.label} icon={chatLink.icon} active={onPage(pathname, conv.id, chatLink)} />
        <DrillRow collapsed={false} label={evidenceLink.label} icon={evidenceLink.icon} active={within("evidence")} onOpen={() => onOpen("evidence")} />
        <NavLink {...row} to={at(signoffLink)} label={signoffLink.label} icon={signoffLink.icon} active={onPage(pathname, conv.id, signoffLink)} needs={conv.needs ? 1 : 0} />
        <DrillRow collapsed={false} label={settingsLink.label} icon={settingsLink.icon} active={within("settings")} onOpen={() => onOpen("settings")} />
      </SidebarMenu>
    </Panel>
  )
}
