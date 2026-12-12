// The page's state and everything that changes it. Components read slices
// with useStore and call the exported functions; nothing else mutates state.
// The state and set live in core.ts; each other module of this folder holds
// one part of the page, and this file names what components may use.

export { agentOf, chatKey, chatOf, dismissToast, emptyDraft, fail, getState, openDialog, shown, shownOf, toast, useStore, useT } from './core';
export { saveCopy, saveDrawn, takeCells, takeDocument, takeFile, takePath, takePicture, takeText } from './take';
export type { TakenFile } from './take';
export type {
  Chat, Dialog, Draft, FindRequest, Listing, McpOf, MobileReplayDone, MobileRun, MobileSaved, Panel, Pending, PreviewSource, PreviewState, PublishRun, SessionsOf,
  State, Toast, Trial, TrialMark, View,
} from './core';
export { boot, saveSettings } from './boot';
export { answerClose } from './closing';
export { openApp, openConnector, setView, togglePane } from './views';
export { closePanel, loadBrowserProfiles, openPanel, patchTrial, putBrowser, putBrowserProfiles, putPlanPreview, setTrial, showPreview, togglePanel, viewAlongside } from './panel';
export {
  addToComposer, againOf, asSent, asTyped, asWritten, attachDropped, attachPasted, clearDraft, dropPreview, fillComposer, focusComposer, setDraft, setDragging, splitAttachments,
  undoDraft, withAttachments,
} from './composer';
export { dropQueued, editQueued, queueMessage, sendQueued } from './queue';
export { hasUserBubble } from './echoes';
export { addAgent, connect, newChat, openSession, refreshAgents, removeAgent, selectAgent, setAgentTitle, stopAgent } from './agents';
export { addNote, forgetNote, loadErrands, loadNotes, mainOf, mainShown, openAssistants, openErrand, openMain, setMainAssistant } from './main';
export { contextUse, effortCommand, effortLabel, effortOf, modelChoices, modelOf, setEffort, setModel } from './models';
export { abort, clearFind, deleteSession, dropPending, levelOf, loadSessions, loadTranscript, openFound, ownRules, sendTo, setLevel, rejectQuestion, renameSession, replyPermission, replyQuestion, resend, resendFrom, send } from './chats';
export { openWindow, windowFocused } from './windows';
export { inOrder, moveSession, orderByTime, pinSession, splitPinned, toggleFold, unpinSession } from './order';
export {
  declineProposal, loadMcp, loadProposals, loadProxy, loadTools, portalCancelSignIn, portalSignIn, portalSignOut, refreshTools, savedShown, saveProposal, saveProxy,
  setMcp, setToolConnector,
} from './connectors';
export { loadApps } from './portal';
export { allowApp, closeApp, endPublish, forgetApp, forgetDraft, keepMaking, loadMaking, makeApp, publishApp, reloadApp, runApp, runAppFolder } from './apps';
export { loadKit, saveKit } from './kit';
export { confirmSchedule, loadSchedules, openRun, openSchedule, removeSchedule, runScheduleNow, saveSchedule } from './schedules';
export { checkForUpdate, installUpdate, updating } from './update';
export {
  compileRecording, compiledMessage, dropRecording, extendRecording, finishRecording, loadMobileLibrary, MOBILE_NAME, mobileCall, MobileError, mobileText,
  recordingMessage, replayMessage, resumeRecording, saveAgain, saveRecording, startRecording, startReplay, stopReplay, tellAssistant,
} from './mobile';
export { chatMarkdown, compactChat, exportChat, forkChat, redoChat, renameChat, sessionTitle, shownMessages, undoChat } from './slash';
