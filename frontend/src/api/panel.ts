// The Files, Preview and Terminal tabs of the panel beside a conversation.

/** A sheet of a workbook, as Excel shows its cells. */
export interface Sheet {
  name: string;
  hidden?: boolean;
  rows: string[][];
  /** Only the first rows or columns are here. */
  more?: boolean;
}

export type PreviewKind =
  | 'page' | 'pdf' | 'image' | 'video' | 'audio' | 'markdown' | 'text' | 'csv' | 'sheet' | 'docx' | 'diagram' | 'other';

/** What the preview panel shows: a file of the project folder, or a page a reply wrote out. */
export interface Preview {
  /** A preview served to the panel's frame; ended with PreviewEnd. */
  id?: string;
  kind: PreviewKind;
  name: string;
  /** Its path in the sandbox, /workspace/...; none for a page of a reply. */
  path?: string;
  size: number;
  /** Which version of the file this is. */
  stamp?: string;
  /** Where a page, a PDF, a picture or a video is served. */
  url?: string;
  text?: string;
  /** What text is written in, by its extension. */
  language?: string;
  /** A document's bytes, base64. */
  data?: string;
  sheets?: Sheet[];
  /** Only the start of the file is here. */
  more?: boolean;
  /** The computer's own app for it may open it. */
  openable?: boolean;
}

/** One file or folder of a folder of the project. */
export interface FileEntry {
  name: string;
  /** In the sandbox: /workspace/... */
  path: string;
  dir: boolean;
  size: number;
  /** Unix milliseconds. */
  modified: number;
}

export interface FileList {
  path: string;
  entries: FileEntry[];
  /** The folder has more than were listed. */
  more: boolean;
}

/** An assistant's terminal as a page opens it. */
export interface TerminalView {
  /** Changes when a new shell starts. */
  id: string;
  running: boolean;
  /** base64: the end of what it drew so far. */
  drawn: string;
  /** Where in all it drew that ends: output from before it is drawn already. */
  at: number;
  code: number;
  /** Why it ended, when it did not end by itself. */
  note: string;
}

/** terminal:output — data (base64) starts at from in all the terminal drew. */
export interface TerminalOutput {
  id: string;
  data: string;
  from: number;
}

/** terminal:exit */
export interface TerminalExit {
  id: string;
  code: number;
  note: string;
}
