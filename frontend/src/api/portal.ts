// What a member signed in to the EFP Portal has there besides apps: shared conversations.

/** Who may open a shared conversation's link: the member's group, every member signed in to the Portal, or anyone. */
export type ShareScope = 'group' | 'members' | 'anyone';

/** How a conversation is shared on the Portal. */
export interface ShareState {
  shared: boolean;
  url?: string;
  scope?: ShareScope;
  /** When the link was made and the copy last sent, in UTC as the Portal writes a time. */
  created?: string;
  updated?: string;
  messages?: number;
  /** The member's group on the Portal. */
  groupName: string;
  /** Whether this Portal allows a link for anyone. */
  anyoneEnabled: boolean;
}
