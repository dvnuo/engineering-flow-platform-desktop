import type { ReactNode } from 'react';

function Icon({ children, size = 16 }: { children: ReactNode; size?: number }) {
  return (
    <svg
      width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
      strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"
    >
      {children}
    </svg>
  );
}

type P = { size?: number };

export const IconPlus = (p: P) => <Icon {...p}><path d="M12 5v14M5 12h14" /></Icon>;
export const IconEdit = (p: P) => <Icon {...p}><path d="M12 20h9" /><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z" /></Icon>;
export const IconArrowUp = (p: P) => <Icon {...p}><path d="M12 19V5M5 12l7-7 7 7" /></Icon>;
export const IconArrowDown = (p: P) => <Icon {...p}><path d="M12 5v14M19 12l-7 7-7-7" /></Icon>;
export const IconStop = (p: P) => <Icon {...p}><rect x="7" y="7" width="10" height="10" rx="1.5" fill="currentColor" stroke="none" /></Icon>;
export const IconSettings = (p: P) => (
  <Icon {...p}>
    <circle cx="12" cy="12" r="3" />
    <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1Z" />
  </Icon>
);
export const IconPlug = (p: P) => <Icon {...p}><path d="M9 2v6M15 2v6M6 8h12v4a6 6 0 0 1-12 0ZM12 18v4" /></Icon>;
export const IconFolder = (p: P) => <Icon {...p}><path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z" /></Icon>;
export const IconTrash = (p: P) => <Icon {...p}><path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3" /></Icon>;
export const IconMore = (p: P) => <Icon {...p}><circle cx="5" cy="12" r="1.2" fill="currentColor" /><circle cx="12" cy="12" r="1.2" fill="currentColor" /><circle cx="19" cy="12" r="1.2" fill="currentColor" /></Icon>;
export const IconChevron = (p: P) => <Icon {...p}><path d="m9 6 6 6-6 6" /></Icon>;
export const IconChevronDown = (p: P) => <Icon {...p}><path d="m6 9 6 6 6-6" /></Icon>;
export const IconChevronUp = (p: P) => <Icon {...p}><path d="m6 15 6-6 6 6" /></Icon>;
export const IconCopy = (p: P) => <Icon {...p}><rect x="9" y="9" width="11" height="11" rx="2" /><path d="M5 15V6a2 2 0 0 1 2-2h9" /></Icon>;
export const IconCheck = (p: P) => <Icon {...p}><path d="m5 12.5 4.5 4.5L19 7.5" /></Icon>;
export const IconX = (p: P) => <Icon {...p}><path d="M6 6l12 12M18 6 6 18" /></Icon>;
export const IconQuote = (p: P) => (
  <Icon {...p}>
    <path d="M10 11H6.5A1.5 1.5 0 0 1 5 9.5v-2A1.5 1.5 0 0 1 6.5 6h2A1.5 1.5 0 0 1 10 7.5V13c0 2.4-1.4 4-4 4.6" />
    <path d="M19 11h-3.5A1.5 1.5 0 0 1 14 9.5v-2A1.5 1.5 0 0 1 15.5 6h2A1.5 1.5 0 0 1 19 7.5V13c0 2.4-1.4 4-4 4.6" />
  </Icon>
);
export const IconAlert = (p: P) => <Icon {...p}><path d="M12 9v4M12 17h.01" /><path d="M10.3 3.9 2.6 17.2A2 2 0 0 0 4.3 20h15.4a2 2 0 0 0 1.7-2.8L13.7 3.9a2 2 0 0 0-3.4 0Z" /></Icon>;
export const IconTerminal = (p: P) => <Icon {...p}><path d="m5 8 4 4-4 4M12 16h7" /><rect x="2" y="4" width="20" height="16" rx="2.5" /></Icon>;
export const IconFile = (p: P) => <Icon {...p}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z" /><path d="M14 3v5h5" /></Icon>;
export const IconFiles = (p: P) => (
  <Icon {...p}><path d="M15 3H10a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h7a2 2 0 0 0 2-2V7Z" /><path d="M15 3v4h4" /><path d="M5 8v11a2 2 0 0 0 2 2h8" /></Icon>
);
export const IconEye = (p: P) => <Icon {...p}><path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z" /><circle cx="12" cy="12" r="2.8" /></Icon>;
export const IconSearch = (p: P) => <Icon {...p}><circle cx="11" cy="11" r="6.5" /><path d="m20 20-4.2-4.2" /></Icon>;
export const IconTool = (p: P) => <Icon {...p}><path d="M14.7 6.3a4 4 0 0 0-5.2 5.2L3 18l3 3 6.5-6.5a4 4 0 0 0 5.2-5.2l-2.6 2.6-2.4-.6-.6-2.4Z" /></Icon>;
export const IconSidebar = (p: P) => <Icon {...p}><rect x="3" y="4" width="18" height="16" rx="2.5" /><path d="M9 4v16" /></Icon>;
export const IconPlay = (p: P) => <Icon {...p}><path d="M7 5v14l12-7Z" /></Icon>;
export const IconPower = (p: P) => <Icon {...p}><path d="M12 3v9M6.3 7.3a8 8 0 1 0 11.4 0" /></Icon>;
export const IconRefresh = (p: P) => <Icon {...p}><path d="M20 11a8 8 0 0 0-14.3-4.5L4 8M4 4v4h4M4 13a8 8 0 0 0 14.3 4.5L20 16M20 20v-4h-4" /></Icon>;
export const IconGlobe = (p: P) => <Icon {...p}><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" /></Icon>;
export const IconBrain = (p: P) => <Icon {...p}><path d="M12 3a7 7 0 0 0-4 12.700V18a1 1 0 0 0 1 1h6a1 1 0 0 0 1-1v-2.300A7 7 0 0 0 12 3ZM9.500 22h5" /></Icon>;
export const IconShield = (p: P) => <Icon {...p}><path d="M12 3 5 6v5c0 4.500 3 8.300 7 10 4-1.700 7-5.500 7-10V6Z" /><path d="m9.500 12 2 2 3.500-4" /></Icon>;
export const IconBox = (p: P) => <Icon {...p}><path d="M21 8 12 3 3 8v8l9 5 9-5ZM3 8l9 5 9-5M12 13v8" /></Icon>;
export const IconChat = (p: P) => <Icon {...p}><path d="M20 12a8 8 0 0 1-11.6 7.1L4 20l1-4.2A8 8 0 1 1 20 12Z" /></Icon>;
export const IconDownload = (p: P) => <Icon {...p}><path d="M12 4v11M7.5 10.500l4.500 4.500 4.500-4.500M5 20h14" /></Icon>;
export const IconHelp = (p: P) => <Icon {...p}><circle cx="12" cy="12" r="9" /><path d="M9.6 9.3a2.5 2.5 0 0 1 4.8.9c0 1.700-2.400 2.200-2.400 3.800M12 17h.01" /></Icon>;
export const IconPin = (p: P) => <Icon {...p}><path d="M12 21s-6.5-5.6-6.5-11a6.5 6.5 0 0 1 13 0c0 5.4-6.5 11-6.5 11Z" /><circle cx="12" cy="10" r="2.3" /></Icon>;
/** A pushpin: a conversation pinned to the top of the list (IconPin is a place). */
export const IconPushpin = (p: P) => (
  <Icon {...p}><path d="M9 3.5h6M10 3.5v5.2l-3.2 3.6v1.9h10.4v-1.9L14 8.7V3.5M12 14.2V21" /></Icon>
);
export const IconGrid = (p: P) => (
  <Icon {...p}>
    <rect x="4" y="4" width="6.5" height="6.5" rx="1.5" /><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5" />
    <rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5" /><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5" />
  </Icon>
);
export const IconShare = (p: P) => (
  <Icon {...p}><circle cx="18" cy="5" r="2.5" /><circle cx="6" cy="12" r="2.5" /><circle cx="18" cy="19" r="2.5" /><path d="m8.2 10.8 7.6-4.5M8.2 13.2l7.6 4.5" /></Icon>
);
export const IconUsers = (p: P) => (
  <Icon {...p}><circle cx="9" cy="8" r="3.5" /><path d="M2.5 20a6.5 6.5 0 0 1 13 0M16 4.6a3.5 3.5 0 0 1 0 6.8M18 14a6.5 6.5 0 0 1 3.5 6" /></Icon>
);
export const IconBuilding = (p: P) => (
  <Icon {...p}><rect x="4" y="3" width="16" height="18" rx="2" /><path d="M9 7h1M14 7h1M9 11h1M14 11h1M9 15h1M14 15h1M10 21v-3h4v3" /></Icon>
);
export const IconFork = (p: P) => (
  <Icon {...p}><circle cx="6" cy="5" r="2.2" /><circle cx="18" cy="5" r="2.2" /><circle cx="12" cy="19" r="2.2" /><path d="M6 7.2v1.3a3 3 0 0 0 3 3h6a3 3 0 0 0 3-3V7.2M12 11.5v5.3" /></Icon>
);
export const IconWindow = (p: P) => (
  <Icon {...p}><path d="M14 4h6v6M20 4l-8 8" /><path d="M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4" /></Icon>
);
export const IconClock = (p: P) => <Icon {...p}><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 2" /></Icon>;
export const IconList = (p: P) => <Icon {...p}><path d="M10 6h10M10 12h10M10 18h10M4 6l1 1 2-2M4 12l1 1 2-2M4 18l1 1 2-2" /></Icon>;
export const IconBack = (p: P) => <Icon {...p}><path d="M19 12H5M11 18l-6-6 6-6" /></Icon>;
export const IconForward = (p: P) => <Icon {...p}><path d="M5 12h14M13 6l6 6-6 6" /></Icon>;
export const IconPointer = (p: P) => <Icon {...p}><path d="M5 3.5 19 10l-6.2 1.8L10 18Z" /><path d="m13 12 5 5" /></Icon>;

// For the cards a conversation can start with, which name Lucide icons (Starters.tsx).
export const IconSparkles = (p: P) => (
  <Icon {...p}><path d="M11 3.5 12.7 8l4.5 1.7-4.5 1.7L11 16l-1.7-4.6L4.8 9.7 9.3 8Z" /><path d="M18 14.5l.8 2 2 .8-2 .8-.8 2-.8-2-2-.8 2-.8Z" /></Icon>
);
export const IconFileText = (p: P) => (
  <Icon {...p}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z" /><path d="M14 3v5h5M9 13h6M9 17h6" /></Icon>
);
export const IconClipboard = (p: P) => (
  <Icon {...p}><rect x="8.5" y="3" width="7" height="3.5" rx="1" /><path d="M15.5 5H17a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h1.5" /><path d="m9 13.5 2 2 4-4" /></Icon>
);
export const IconClipboardList = (p: P) => (
  <Icon {...p}><rect x="8.5" y="3" width="7" height="3.5" rx="1" /><path d="M15.5 5H17a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h1.5" /><path d="M9 11h6M9 15h6" /></Icon>
);
export const IconBook = (p: P) => (
  <Icon {...p}><path d="M12 7v13M12 7a3 3 0 0 0-3-3H3.5v13.5H9a3 3 0 0 1 3 2.5 3 3 0 0 1 3-2.5h5.5V4H15a3 3 0 0 0-3 3Z" /></Icon>
);
export const IconBookText = (p: P) => (
  <Icon {...p}><path d="M5 18.5V5a2 2 0 0 1 2-2h12v14H7a2 2 0 0 0-2 2 2 2 0 0 0 2 2h12v-4" /><path d="M9 7.5h6M9 11h4" /></Icon>
);
export const IconPullRequest = (p: P) => (
  <Icon {...p}><circle cx="6" cy="6" r="2.2" /><circle cx="6" cy="18" r="2.2" /><circle cx="18" cy="18" r="2.2" /><path d="M6 8.2v7.6M18 15.8V9a3 3 0 0 0-3-3h-4M13 3.5 10.5 6 13 8.5" /></Icon>
);
export const IconBranch = (p: P) => (
  <Icon {...p}><circle cx="6" cy="6" r="2.2" /><circle cx="6" cy="18" r="2.2" /><circle cx="18" cy="7" r="2.2" /><path d="M6 8.2v7.6M18 9.2a7 7 0 0 1-7 7H8" /></Icon>
);
export const IconPackageSearch = (p: P) => (
  <Icon {...p}><path d="M20.5 11V8L12 3.5 3.5 8v8l8.5 4.5M3.5 8l8.5 4.5L20.5 8M12 12.5v8" /><circle cx="17.5" cy="17" r="2.5" /><path d="m21 20.5-1.7-1.7" /></Icon>
);
export const IconScroll = (p: P) => (
  <Icon {...p}><path d="M17 17V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v2h4" /><path d="M7 5v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-2H11v2a2 2 0 0 1-2 2M10.5 8h3M10.5 12h3" /></Icon>
);
export const IconPhone = (p: P) => <Icon {...p}><rect x="6.5" y="2.5" width="11" height="19" rx="2.5" /><path d="M11 18h2" /></Icon>;
export const IconStethoscope = (p: P) => (
  <Icon {...p}><path d="M5 3H4v5a5 5 0 0 0 10 0V3h-1M9 13v1.5a5.5 5.5 0 0 0 11 0V13" /><circle cx="20" cy="11" r="2" /></Icon>
);
export const IconWorkflow = (p: P) => (
  <Icon {...p}><rect x="3" y="3" width="7" height="7" rx="1.5" /><rect x="14" y="14" width="7" height="7" rx="1.5" /><path d="M6.5 10v4a3.5 3.5 0 0 0 3.5 3.5h4" /></Icon>
);
export const IconBug = (p: P) => (
  <Icon {...p}><rect x="7" y="8" width="10" height="12.5" rx="5" /><path d="M12 12v8.5M9 8a3 3 0 0 1 6 0M7 13H3.5M20.5 13H17M7.5 17.5 4.5 19.5M16.5 17.5l3 2M7.5 9.5 5 7.5M16.5 9.5l2.5-2" /></Icon>
);
export const IconCode = (p: P) => <Icon {...p}><path d="m15.5 17.5 5.5-5.5-5.5-5.5M8.5 6.5 3 12l5.5 5.5" /></Icon>;
export const IconGauge = (p: P) => <Icon {...p}><path d="M4 18a9 9 0 1 1 16 0" /><circle cx="12" cy="15" r="1.6" /><path d="m13.2 13.8 3.3-4.3" /></Icon>;
export const IconServer = (p: P) => (
  <Icon {...p}><rect x="3" y="3.5" width="18" height="7" rx="2" /><rect x="3" y="13.5" width="18" height="7" rx="2" /><path d="M7 7h.01M7 17h.01" /></Icon>
);
export const IconLayers = (p: P) => <Icon {...p}><path d="M12 3 2.5 8l9.5 5 9.5-5Z" /><path d="m2.5 12.5 9.5 5 9.5-5M2.5 17l9.5 5 9.5-5" /></Icon>;
export const IconRocket = (p: P) => (
  <Icon {...p}><path d="M9.5 14.5 7 12l2-3.5C11.5 4.5 15.5 3 20.5 3.5c.5 5-1 9-5 11.5Z" /><path d="M9 8.5H5.5L3.5 11 7 12M15.5 15v3.5l-2.5 2-1-3.5M6.5 17.5 4 20" /><circle cx="15" cy="9" r="1.4" /></Icon>
);
export const IconCompass = (p: P) => <Icon {...p}><circle cx="12" cy="12" r="9" /><path d="m15.5 8.5-2 5-5 2 2-5Z" /></Icon>;
