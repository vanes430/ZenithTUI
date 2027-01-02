import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  clearGroupNotes,
  fetchGroupNotes,
  rpc,
  saveGroupNotes,
} from '../lib/api';
import type { ManageGroupItem, ManageUserItem } from '../types/zenith';

type UserSortMode = 'smart' | 'messages' | 'tokens' | 'name' | 'recent';
type GroupSortMode = 'name' | 'status' | 'users';

const USER_SORT_MODES: ReadonlyArray<UserSortMode> = [
  'smart',
  'messages',
  'tokens',
  'name',
  'recent',
];
const GROUP_SORT_MODES: ReadonlyArray<GroupSortMode> = ['name', 'status', 'users'];
const MAX_GROUP_NOTES_CHARS = 12000;
const CONFIRM_WINDOW_MS = 5000;

interface ManageDataResponse {
  users?: ManageUserItem[] | null;
  groups?: ManageGroupItem[] | null;
}

interface TextResultResponse {
  out?: string;
}

interface ToggleGroupResponse {
  unlocked: boolean;
}

interface StatusBanner {
  text: string;
  isError: boolean;
}

interface NotesModalState {
  open: boolean;
  jid: string;
  groupName: string;
  updated: string;
  content: string;
  original: string;
  loading: boolean;
  saving: boolean;
  clearing: boolean;
  status: StatusBanner | null;
}

const EMPTY_NOTES_MODAL: NotesModalState = {
  open: false,
  jid: '',
  groupName: '',
  updated: '',
  content: '',
  original: '',
  loading: false,
  saving: false,
  clearing: false,
  status: null,
};

function compareInt(a: number, b: number, desc: boolean): number {
  if (a === b) return 0;
  return desc ? (a > b ? -1 : 1) : a < b ? -1 : 1;
}

function compareString(a: string, b: string, desc: boolean): number {
  if (a === b) return 0;
  return desc ? (a > b ? -1 : 1) : a < b ? -1 : 1;
}

function compareBool(a: boolean, b: boolean, desc: boolean): number {
  if (a === b) return 0;
  if (desc) return a ? -1 : 1;
  return !a ? -1 : 1;
}

function normalizeGroupKey(value: string): string {
  const trimmed = value.trim();
  if (!trimmed) return '';
  const at = trimmed.indexOf('@');
  return at >= 0 ? trimmed.slice(0, at) : trimmed;
}

function manageLastFour(value: string): string {
  const trimmed = value.trim();
  const at = trimmed.indexOf('@');
  const base = at >= 0 ? trimmed.slice(0, at) : trimmed;
  return base.length > 4 ? base.slice(base.length - 4) : base;
}

function formatEstimatedTokens(count: number): string {
  if (count < 1000) {
    return String(count < 0 ? 0 : count);
  }
  return `${(count / 1000).toFixed(1)}k`;
}

function formatManageNotesChars(count: number): string {
  if (count < 1000) {
    return String(count);
  }
  return `${(count / 1000).toFixed(1)}k`;
}

function userSortLabel(mode: UserSortMode): string {
  return mode === 'messages' ? 'msgs' : mode;
}

function sortArrow(desc: boolean): string {
  return desc ? '↓' : '↑';
}

function nextInCycle<T>(items: ReadonlyArray<T>, current: T): T {
  const idx = items.indexOf(current);
  return items[(idx + 1) % items.length] ?? current;
}

function resolveGroupLabel(groupKey: string, groups: ReadonlyArray<ManageGroupItem>): string {
  const trimmed = groupKey.trim();
  if (!trimmed) return '';
  const keyID = normalizeGroupKey(trimmed);
  for (const group of groups) {
    const jidID = normalizeGroupKey(group.JID);
    if (group.JID === trimmed || jidID === keyID) {
      if (group.Name.trim()) return `@${group.Name.trim()}`;
      break;
    }
  }
  const last = manageLastFour(trimmed);
  return last ? `#${last}` : '';
}

function splitUserKey(
  user: ManageUserItem,
  groups: ReadonlyArray<ManageGroupItem>,
): { primary: string; nameLabel: string; sublabel: string; groupKey: string } {
  const raw = user.UserID ?? '';
  let primary = raw;
  let sublabel = '';
  let groupKey = '';

  const splitIdx = raw.lastIndexOf('__');
  if (splitIdx >= 0) {
    groupKey = raw.slice(0, splitIdx);
    const userPart = raw.slice(splitIdx + 2);
    if (userPart) {
      const at = userPart.indexOf('@');
      primary = at > 0 ? userPart.slice(0, at) : userPart;
    }
    sublabel = resolveGroupLabel(groupKey, groups);
  } else if (primary) {
    sublabel = '@DM';
  }

  if (!primary) primary = 'user';
  const name = (user.Name ?? '').trim();
  const nameLabel = name ? ` (${name})` : '';
  return { primary, nameLabel, sublabel, groupKey };
}

function userSortNameKey(user: ManageUserItem): string {
  const name = (user.Name ?? '').trim().toLowerCase();
  return name || (user.UserID ?? '').toLowerCase();
}

function groupNameKey(group: ManageGroupItem): string {
  const name = (group.Name ?? '').trim().toLowerCase();
  return name || (group.JID ?? '').toLowerCase();
}

function sortManageUsers(
  users: ReadonlyArray<ManageUserItem>,
  groups: ReadonlyArray<ManageGroupItem>,
  mode: UserSortMode,
  desc: boolean,
): ManageUserItem[] {
  const groupStats = new Map<string, { count: number; msgs: number }>();
  const annotated = users.map((user) => {
    const raw = user.UserID ?? '';
    const idx = raw.lastIndexOf('__');
    const group = idx >= 0 ? raw.slice(0, idx) : '';
    if (group) {
      const stat = groupStats.get(group) ?? { count: 0, msgs: 0 };
      stat.count += 1;
      stat.msgs += user.Messages;
      groupStats.set(group, stat);
    }
    return { user, group };
  });

  const groupNameFor = (gid: string): string => {
    const keyID = normalizeGroupKey(gid);
    for (const group of groups) {
      if (group.JID === gid || normalizeGroupKey(group.JID) === keyID) {
        return (group.Name ?? '').toLowerCase();
      }
    }
    return '';
  };

  annotated.sort((a, b) => {
    switch (mode) {
      case 'messages': {
        const cmp = compareInt(a.user.Messages, b.user.Messages, desc);
        return cmp !== 0 ? cmp : compareString(a.user.UserID, b.user.UserID, false);
      }
      case 'tokens': {
        const cmp = compareInt(a.user.EstTokens, b.user.EstTokens, desc);
        return cmp !== 0 ? cmp : compareString(a.user.UserID, b.user.UserID, false);
      }
      case 'name': {
        const cmp = compareString(userSortNameKey(a.user), userSortNameKey(b.user), desc);
        return cmp !== 0 ? cmp : compareString(a.user.UserID, b.user.UserID, false);
      }
      case 'recent': {
        const cmp = compareString(a.user.UpdatedAt ?? '', b.user.UpdatedAt ?? '', desc);
        return cmp !== 0 ? cmp : compareString(a.user.UserID, b.user.UserID, false);
      }
      default: {
        const aIsDM = a.group === '';
        const bIsDM = b.group === '';
        if (aIsDM !== bIsDM) return aIsDM ? -1 : 1;
        if (a.group && b.group && a.group !== b.group) {
          const sa = groupStats.get(a.group) ?? { count: 0, msgs: 0 };
          const sb = groupStats.get(b.group) ?? { count: 0, msgs: 0 };
          if (sa.count !== sb.count) return sb.count - sa.count;
          if (sa.msgs !== sb.msgs) return sb.msgs - sa.msgs;
          const na = groupNameFor(a.group);
          const nb = groupNameFor(b.group);
          if (na !== nb) return na < nb ? -1 : 1;
          return a.group < b.group ? -1 : 1;
        }
        const cmp = compareInt(a.user.Messages, b.user.Messages, desc);
        return cmp !== 0 ? cmp : compareString(a.user.UserID, b.user.UserID, false);
      }
    }
  });

  return annotated.map((entry) => entry.user);
}

function sortManageGroups(
  groups: ReadonlyArray<ManageGroupItem>,
  users: ReadonlyArray<ManageUserItem>,
  mode: GroupSortMode,
  desc: boolean,
): ManageGroupItem[] {
  const userCounts = new Map<string, number>();
  for (const user of users) {
    const raw = user.UserID ?? '';
    const idx = raw.lastIndexOf('__');
    if (idx < 0) continue;
    const key = normalizeGroupKey(raw.slice(0, idx));
    if (key) userCounts.set(key, (userCounts.get(key) ?? 0) + 1);
  }

  const copy = [...groups];
  copy.sort((a, b) => {
    switch (mode) {
      case 'status': {
        const cmp = compareBool(a.Unlocked, b.Unlocked, desc);
        if (cmp !== 0) return cmp;
        const nc = compareString(groupNameKey(a), groupNameKey(b), false);
        return nc !== 0 ? nc : compareString(a.JID, b.JID, false);
      }
      case 'users': {
        const ac = userCounts.get(normalizeGroupKey(a.JID)) ?? 0;
        const bc = userCounts.get(normalizeGroupKey(b.JID)) ?? 0;
        const cmp = compareInt(ac, bc, desc);
        if (cmp !== 0) return cmp;
        const nc = compareString(groupNameKey(a), groupNameKey(b), false);
        return nc !== 0 ? nc : compareString(a.JID, b.JID, false);
      }
      default: {
        const cmp = compareString(groupNameKey(a), groupNameKey(b), desc);
        return cmp !== 0 ? cmp : compareString(a.JID, b.JID, false);
      }
    }
  });
  return copy;
}

function countChars(value: string): number {
  return Array.from(value).length;
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export function ManageTab() {
  const [users, setUsers] = useState<ManageUserItem[]>([]);
  const [groups, setGroups] = useState<ManageGroupItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState('');
  const [status, setStatus] = useState<StatusBanner | null>(null);
  const [busyAction, setBusyAction] = useState(false);

  const [activeCol, setActiveCol] = useState<0 | 1>(0);
  const [search, setSearch] = useState('');
  const [searchFocused, setSearchFocused] = useState(false);

  const [userSort, setUserSort] = useState<UserSortMode>('smart');
  const [userSortDesc, setUserSortDesc] = useState(true);
  const [groupSort, setGroupSort] = useState<GroupSortMode>('name');
  const [groupSortDesc, setGroupSortDesc] = useState(false);

  const [selectedUserID, setSelectedUserID] = useState<string | null>(null);
  const [selectedGroupJID, setSelectedGroupJID] = useState<string | null>(null);

  const [notes, setNotes] = useState<NotesModalState>(EMPTY_NOTES_MODAL);

  const searchInputRef = useRef<HTMLInputElement>(null);
  const userListRef = useRef<HTMLDivElement>(null);
  const groupListRef = useRef<HTMLDivElement>(null);
  const notesGutterRef = useRef<HTMLDivElement>(null);
  const notesTextareaRef = useRef<HTMLTextAreaElement>(null);
  const confirmRef = useRef<{ action: string; until: number } | null>(null);

  const refresh = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const data = await rpc<ManageDataResponse>('manage_data');
      setUsers(Array.isArray(data?.users) ? data.users : []);
      setGroups(Array.isArray(data?.groups) ? data.groups : []);
      setLoaded(true);
      setStatus((prev) => (prev?.isError ? null : prev));
    } catch (err) {
      const msg = errorText(err);
      setError(msg);
      setStatus({ text: `✗ ${msg}`, isError: true });
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const query = search.trim().toLowerCase();

  const sortedUsers = useMemo(
    () => sortManageUsers(users, groups, userSort, userSortDesc),
    [users, groups, userSort, userSortDesc],
  );

  const filteredUsers = useMemo(() => {
    if (!query) return sortedUsers;
    return sortedUsers.filter((user) => {
      if (
        (user.UserID ?? '').toLowerCase().includes(query) ||
        (user.Name ?? '').toLowerCase().includes(query)
      ) {
        return true;
      }
      const raw = user.UserID ?? '';
      const idx = raw.lastIndexOf('__');
      if (idx >= 0) {
        const label = resolveGroupLabel(raw.slice(0, idx), groups);
        if (label.toLowerCase().includes(query)) return true;
      }
      return false;
    });
  }, [sortedUsers, groups, query]);

  const sortedGroups = useMemo(
    () => sortManageGroups(groups, users, groupSort, groupSortDesc),
    [groups, users, groupSort, groupSortDesc],
  );

  const filteredGroups = useMemo(() => {
    if (!query) return sortedGroups;
    return sortedGroups.filter(
      (group) =>
        (group.Name ?? '').toLowerCase().includes(query) ||
        (group.JID ?? '').toLowerCase().includes(query),
    );
  }, [sortedGroups, query]);

  const userFocusIndex = useMemo(() => {
    if (filteredUsers.length === 0) return -1;
    if (!selectedUserID) return 0;
    const idx = filteredUsers.findIndex((u) => u.UserID === selectedUserID);
    return idx >= 0 ? idx : 0;
  }, [filteredUsers, selectedUserID]);

  const groupFocusIndex = useMemo(() => {
    if (filteredGroups.length === 0) return -1;
    if (!selectedGroupJID) return 0;
    const idx = filteredGroups.findIndex((g) => g.JID === selectedGroupJID);
    return idx >= 0 ? idx : 0;
  }, [filteredGroups, selectedGroupJID]);

  const selectedUser = userFocusIndex >= 0 ? filteredUsers[userFocusIndex] : null;
  const selectedGroup = groupFocusIndex >= 0 ? filteredGroups[groupFocusIndex] : null;

  useEffect(() => {
    if (userFocusIndex < 0 || !userListRef.current) return;
    const row = userListRef.current.querySelector<HTMLElement>(
      `[data-user-idx="${userFocusIndex}"]`,
    );
    row?.scrollIntoView({ block: 'nearest' });
  }, [userFocusIndex]);

  useEffect(() => {
    if (groupFocusIndex < 0 || !groupListRef.current) return;
    const row = groupListRef.current.querySelector<HTMLElement>(
      `[data-group-idx="${groupFocusIndex}"]`,
    );
    row?.scrollIntoView({ block: 'nearest' });
  }, [groupFocusIndex]);

  const cycleSort = useCallback((column: 0 | 1) => {
    if (column === 0) {
      setUserSort((prev) => {
        const next = nextInCycle(USER_SORT_MODES, prev);
        setUserSortDesc(next !== 'name');
        return next;
      });
    } else {
      setGroupSort((prev) => {
        const next = nextInCycle(GROUP_SORT_MODES, prev);
        setGroupSortDesc(next !== 'name');
        return next;
      });
    }
  }, []);

  const toggleSortOrder = useCallback((column: 0 | 1) => {
    if (column === 0) {
      setUserSortDesc((prev) => !prev);
    } else {
      setGroupSortDesc((prev) => !prev);
    }
  }, []);

  const handleCompact = useCallback(async () => {
    if (!selectedUser) {
      setStatus({ text: '✗ no user selected', isError: true });
      return;
    }
    const target = selectedUser.UserID;
    setBusyAction(true);
    setStatus({ text: `… compacting ${target}`, isError: false });
    try {
      const res = await rpc<TextResultResponse>('compact', { target });
      setStatus({ text: `✓ ${res?.out || `compacted ${target}`}`, isError: false });
      await refresh();
    } catch (err) {
      setStatus({ text: `✗ compact ${target}: ${errorText(err)}`, isError: true });
    } finally {
      setBusyAction(false);
    }
  }, [selectedUser, refresh]);

  const handleDelete = useCallback(async () => {
    if (!selectedUser) {
      setStatus({ text: '✗ no user selected', isError: true });
      return;
    }
    const target = selectedUser.UserID;
    setBusyAction(true);
    setStatus({ text: `… deleting ${target}`, isError: false });
    try {
      const res = await rpc<TextResultResponse>('reset', { target });
      setStatus({ text: `✓ ${res?.out || `deleted ${target}`}`, isError: false });
      await refresh();
    } catch (err) {
      setStatus({ text: `✗ delete ${target}: ${errorText(err)}`, isError: true });
    } finally {
      setBusyAction(false);
    }
  }, [selectedUser, refresh]);

  const handleToggleGroup = useCallback(async () => {
    if (!selectedGroup) {
      setStatus({ text: '✗ no group selected', isError: true });
      return;
    }
    const jid = selectedGroup.JID;
    const name = selectedGroup.Name.trim() || jid;
    setBusyAction(true);
    setStatus({ text: '… updating group', isError: false });
    try {
      const res = await rpc<ToggleGroupResponse>('toggle_group', { jid });
      const unlocked = Boolean(res?.unlocked);
      setGroups((prev) => prev.map((g) => (g.JID === jid ? { ...g, Unlocked: unlocked } : g)));
      setStatus({
        text: unlocked ? `✓ Unlocked ${name}` : `✓ Locked ${name}`,
        isError: false,
      });
    } catch (err) {
      setStatus({ text: `✗ toggle group: ${errorText(err)}`, isError: true });
    } finally {
      setBusyAction(false);
    }
  }, [selectedGroup]);

  const openNotesModal = useCallback(async () => {
    if (!selectedGroup) {
      setStatus({ text: '✗ no group selected', isError: true });
      return;
    }
    const jid = selectedGroup.JID;
    const groupName = selectedGroup.Name.trim() || jid;
    confirmRef.current = null;
    setNotes({
      open: true,
      jid,
      groupName,
      updated: selectedGroup.NotesUpdated ?? '',
      content: '',
      original: '',
      loading: true,
      saving: false,
      clearing: false,
      status: { text: 'loading…', isError: false },
    });
    try {
      const res = await fetchGroupNotes(jid);
      const raw = (res?.content ?? '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
      const maybeUpdated = (res as { updated?: unknown } | null)?.updated;
      const updated =
        typeof maybeUpdated === 'string'
          ? maybeUpdated
          : selectedGroup.NotesUpdated ?? '';
      setNotes((prev) =>
        prev.open && prev.jid === jid
          ? {
              ...prev,
              content: raw,
              original: raw,
              updated,
              loading: false,
              status: null,
            }
          : prev,
      );
      window.setTimeout(() => notesTextareaRef.current?.focus(), 0);
    } catch (err) {
      setNotes((prev) =>
        prev.open && prev.jid === jid
          ? {
              ...prev,
              loading: false,
              status: { text: `✗ ${errorText(err)}`, isError: true },
            }
          : prev,
      );
    }
  }, [selectedGroup]);

  const notesDirty = notes.open && notes.content !== notes.original;
  const notesCharCount = useMemo(() => countChars(notes.content), [notes.content]);
  const notesLineCount = useMemo(
    () => Math.max(1, notes.content.split('\n').length),
    [notes.content],
  );

  const confirmNotesAction = useCallback((action: string, warning: string): boolean => {
    const now = Date.now();
    const pending = confirmRef.current;
    if (pending && pending.action === action && now < pending.until) {
      confirmRef.current = null;
      return true;
    }
    confirmRef.current = { action, until: now + CONFIRM_WINDOW_MS };
    setNotes((prev) => ({ ...prev, status: { text: warning, isError: true } }));
    return false;
  }, []);

  const handleSaveNotes = useCallback(async () => {
    if (!notes.open || notes.loading || notes.saving || notes.clearing) return;
    if (notesCharCount > MAX_GROUP_NOTES_CHARS) {
      setNotes((prev) => ({
        ...prev,
        status: {
          text: `✗ exceeds ${MAX_GROUP_NOTES_CHARS} char limit (${notesCharCount})`,
          isError: true,
        },
      }));
      return;
    }
    const jid = notes.jid;
    const content = notes.content;
    confirmRef.current = null;
    setNotes((prev) => ({ ...prev, saving: true, status: { text: 'saving…', isError: false } }));
    try {
      await saveGroupNotes(jid, content);
      setNotes((prev) =>
        prev.open && prev.jid === jid
          ? {
              ...prev,
              original: content,
              saving: false,
              status: { text: '✓ Saved', isError: false },
            }
          : prev,
      );
      await refresh();
    } catch (err) {
      setNotes((prev) =>
        prev.open && prev.jid === jid
          ? {
              ...prev,
              saving: false,
              status: { text: `✗ ${errorText(err)}`, isError: true },
            }
          : prev,
      );
    }
  }, [notes.open, notes.loading, notes.saving, notes.clearing, notes.jid, notes.content, notesCharCount, refresh]);

  const handleClearNotes = useCallback(async () => {
    if (!notes.open || notes.loading || notes.saving || notes.clearing) return;
    if (
      !confirmNotesAction(
        'clear-manage-notes',
        '⚠ Press Clear again within 5s to clear group notes',
      )
    ) {
      return;
    }
    const jid = notes.jid;
    setNotes((prev) => ({ ...prev, clearing: true, status: { text: 'clearing…', isError: false } }));
    try {
      await clearGroupNotes(jid);
      setNotes((prev) =>
        prev.open && prev.jid === jid
          ? {
              ...prev,
              content: '',
              original: '',
              clearing: false,
              status: { text: '✓ Cleared', isError: false },
            }
          : prev,
      );
      await refresh();
    } catch (err) {
      setNotes((prev) =>
        prev.open && prev.jid === jid
          ? {
              ...prev,
              clearing: false,
              status: { text: `✗ ${errorText(err)}`, isError: true },
            }
          : prev,
      );
    }
  }, [notes.open, notes.loading, notes.saving, notes.clearing, notes.jid, confirmNotesAction, refresh]);

  const handleCloseNotes = useCallback(() => {
    if (
      notesDirty &&
      !confirmNotesAction(
        'close-manage-notes',
        '⚠ Unsaved changes — press Esc again within 5s to discard',
      )
    ) {
      return;
    }
    confirmRef.current = null;
    setNotes(EMPTY_NOTES_MODAL);
  }, [notesDirty, confirmNotesAction]);

  // Global keyboard shortcuts for the Manage tab and Group Notes modal.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.altKey) return;

      if (notes.open) {
        if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
          event.preventDefault();
          void handleSaveNotes();
          return;
        }
        if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'x') {
          event.preventDefault();
          void handleClearNotes();
          return;
        }
        if (event.key === 'Escape') {
          event.preventDefault();
          handleCloseNotes();
        }
        return;
      }

      if (event.ctrlKey || event.metaKey) return;

      const target = event.target as HTMLElement | null;
      const isSearchTarget = target === searchInputRef.current;
      const isTextInput =
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        target?.isContentEditable;

      if (isSearchTarget) {
        if (event.key === 'Escape') {
          event.preventDefault();
          setSearch('');
          searchInputRef.current?.blur();
        } else if (event.key === 'Enter') {
          event.preventDefault();
          searchInputRef.current?.blur();
        }
        return;
      }

      if (isTextInput) return;

      switch (event.key) {
        case '/':
          event.preventDefault();
          searchInputRef.current?.focus();
          break;
        case 'Escape':
          if (search) {
            event.preventDefault();
            setSearch('');
          }
          break;
        case 'Tab':
          event.preventDefault();
          setActiveCol((prev) => (prev === 0 ? 1 : 0));
          break;
        case 'ArrowUp':
          event.preventDefault();
          if (activeCol === 0 && filteredUsers.length > 0) {
            const nextUser = filteredUsers[Math.max(0, userFocusIndex - 1)];
            if (nextUser) setSelectedUserID(nextUser.UserID);
          } else if (activeCol === 1 && filteredGroups.length > 0) {
            const nextGroup = filteredGroups[Math.max(0, groupFocusIndex - 1)];
            if (nextGroup) setSelectedGroupJID(nextGroup.JID);
          }
          break;
        case 'ArrowDown':
          event.preventDefault();
          if (activeCol === 0 && filteredUsers.length > 0) {
            const nextUser = filteredUsers[Math.min(filteredUsers.length - 1, userFocusIndex + 1)];
            if (nextUser) setSelectedUserID(nextUser.UserID);
          } else if (activeCol === 1 && filteredGroups.length > 0) {
            const nextGroup = filteredGroups[Math.min(filteredGroups.length - 1, groupFocusIndex + 1)];
            if (nextGroup) setSelectedGroupJID(nextGroup.JID);
          }
          break;
        case 's':
        case 'S':
          event.preventDefault();
          cycleSort(activeCol);
          break;
        case 'o':
        case 'O':
          event.preventDefault();
          toggleSortOrder(activeCol);
          break;
        case 'r':
        case 'R':
          event.preventDefault();
          void refresh();
          break;
        case 'c':
        case 'C':
          event.preventDefault();
          void handleCompact();
          break;
        case 'd':
        case 'D':
          event.preventDefault();
          void handleDelete();
          break;
        case 'n':
        case 'N':
          event.preventDefault();
          void openNotesModal();
          break;
        case ' ':
          event.preventDefault();
          void handleToggleGroup();
          break;
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    notes.open,
    handleSaveNotes,
    handleClearNotes,
    handleCloseNotes,
    search,
    activeCol,
    filteredUsers,
    filteredGroups,
    userFocusIndex,
    groupFocusIndex,
    cycleSort,
    toggleSortOrder,
    refresh,
    handleCompact,
    handleDelete,
    openNotesModal,
    handleToggleGroup,
  ]);

  const filtering = query.length > 0;
  const userTitle = filtering
    ? `USERS · ${filteredUsers.length}/${users.length}`
    : `USERS · ${users.length}`;
  const groupTitle = filtering
    ? `GROUPS · ${filteredGroups.length}/${groups.length}`
    : `GROUPS · ${groups.length}`;

  const notesLineNumbers = useMemo(() => {
    const arr: number[] = [];
    for (let i = 1; i <= notesLineCount; i += 1) arr.push(i);
    return arr;
  }, [notesLineCount]);

  return (
    <div className="relative flex h-full w-full gap-2 overflow-hidden p-2 pt-3">
      {/* Left Card: Users (~72%) */}
      <section
        onMouseDown={() => setActiveCol(0)}
        className={`relative flex min-w-0 flex-1 flex-col border bg-[var(--bg)] ${
          activeCol === 0 ? 'border-[#bd93f9]' : 'border-[#44475a]'
        }`}
      >
        {/* Top border pills: Search (left) & Sort (right) */}
        <div className="pointer-events-none absolute -top-2.5 right-2 left-2 flex items-center justify-between gap-2">
          <div
            className={`pointer-events-auto flex items-center gap-1 px-1.5 py-0 text-[11px] ${
              searchFocused || search
                ? 'bg-[#8be9fd] font-bold text-[#282a36]'
                : 'bg-[#44475a] text-[#dce4f7]'
            }`}
          >
            <span className="select-none">/</span>
            <input
              ref={searchInputRef}
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              onFocus={() => setSearchFocused(true)}
              onBlur={() => setSearchFocused(false)}
              placeholder="search…"
              aria-label="Filter users and groups"
              className={`w-36 bg-transparent text-[11px] outline-none placeholder:opacity-60 sm:w-44 ${
                searchFocused || search
                  ? 'text-[#282a36] placeholder:text-[#282a36]'
                  : 'text-[#dce4f7] placeholder:text-[#a0aed6]'
              }`}
            />
            {search && (
              <button
                type="button"
                onClick={() => setSearch('')}
                className="cursor-pointer px-0.5 text-[10px] hover:opacity-80"
                title="Clear search (Esc)"
              >
                ×
              </button>
            )}
          </div>

          <div className="pointer-events-auto flex items-center gap-1">
            <button
              type="button"
              onClick={() => {
                setActiveCol(0);
                cycleSort(0);
              }}
              title="Cycle users sort mode (s)"
              className={`cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] whitespace-nowrap transition-colors hover:bg-[#6272a4] ${
                activeCol === 0 ? 'text-[#8be9fd]' : 'text-[#dce4f7]'
              }`}
            >
              [s] {userSortLabel(userSort)} {sortArrow(userSortDesc)}
            </button>
            <button
              type="button"
              onClick={() => {
                setActiveCol(0);
                toggleSortOrder(0);
              }}
              title="Toggle users sort order (o)"
              className="cursor-pointer bg-[#44475a] px-1.5 py-0 text-[11px] text-[#a0aed6] transition-colors hover:bg-[#6272a4] hover:text-[#ffffff]"
            >
              [o]
            </button>
          </div>
        </div>

        {/* Section header divider */}
        <div className="flex shrink-0 items-center gap-2 px-2.5 pt-3 pb-1 text-[11px] text-[#dce4f7] select-none">
          <span className="whitespace-nowrap">{userTitle}</span>
          <span className="h-px flex-1 bg-[#44475a]" />
        </div>

        {/* Users list */}
        <div ref={userListRef} className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-1">
          {filteredUsers.length === 0 ? (
            <div className="px-1.5 py-1 text-xs">
              {loading ? (
                <span className="text-[#a0aed6]">loading…</span>
              ) : error ? (
                <span className="text-[#ff5555]">error: {error}</span>
              ) : !loaded ? (
                <span className="text-[#a0aed6]">click Refresh to load</span>
              ) : (
                <span className="text-[#a0aed6]">
                  {filtering ? 'no matching users' : 'no users yet'}
                </span>
              )}
            </div>
          ) : (
            filteredUsers.map((user, index) => {
              const selected = index === userFocusIndex;
              const { primary, nameLabel, sublabel } = splitUserKey(user, groups);
              const fullLabel = `${primary}${nameLabel}${sublabel ? ` ${sublabel}` : ''}`;
              return (
                <button
                  key={user.UserID}
                  type="button"
                  data-user-idx={index}
                  onClick={() => {
                    setActiveCol(0);
                    setSelectedUserID(user.UserID);
                  }}
                  className={`flex w-full cursor-pointer items-center justify-between gap-2 px-1.5 py-0.5 text-left text-xs transition-colors ${
                    selected && activeCol === 0
                      ? 'bg-[#44475a]/70 text-[#ffffff]'
                      : selected
                        ? 'bg-[#44475a]/35 text-[#dce4f7]'
                        : 'text-[#ffffff] hover:bg-[#44475a]/30'
                  }`}
                >
                  <span className="flex min-w-0 items-center truncate">
                    <span
                      className={`mr-1.5 shrink-0 select-none ${
                        selected && activeCol === 0
                          ? 'text-[#8be9fd]'
                          : selected
                            ? 'text-[#a0aed6]'
                            : 'text-transparent'
                      }`}
                    >
                      {selected && activeCol === 0 ? '▌' : '·'}
                    </span>
                    <span className="truncate" title={fullLabel}>
                      {fullLabel}
                    </span>
                  </span>

                  <span className="flex shrink-0 items-center gap-1.5 text-[11px] whitespace-nowrap">
                    <span className="text-[#dce4f7]">
                      u:{user.UserMsgs} b:{user.BotMsgs} · ~{formatEstimatedTokens(user.EstTokens)}
                    </span>
                    {user.HasMemory && (
                      <span className="font-medium text-[#50fa7b]">[mem]</span>
                    )}
                  </span>
                </button>
              );
            })
          )}
        </div>

        {/* Users bottom actions */}
        <div className="flex shrink-0 items-center justify-end gap-1.5 border-t border-[#44475a]/60 px-2 py-1.5">
          <button
            type="button"
            disabled={busyAction || !selectedUser}
            onClick={() => void handleCompact()}
            className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#8be9fd] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
          >
            [c] Compact
          </button>
          <button
            type="button"
            disabled={busyAction || !selectedUser}
            onClick={() => void handleDelete()}
            className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#ff5555] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
          >
            [d] Delete
          </button>
          <button
            type="button"
            disabled={loading}
            onClick={() => void refresh()}
            className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#bd93f9] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
          >
            [r] Refresh
          </button>
        </div>
      </section>

      {/* Right Card: Groups (~28%, min-w-[300px]) */}
      <section
        onMouseDown={() => setActiveCol(1)}
        className={`relative flex w-[28%] min-w-[300px] shrink-0 flex-col border bg-[var(--bg)] ${
          activeCol === 1 ? 'border-[#bd93f9]' : 'border-[#44475a]'
        }`}
      >
        {/* Top border pills: Sort (left) & Status (right) */}
        <div className="pointer-events-none absolute -top-2.5 right-2 left-2 flex items-center justify-between gap-2">
          <div className="pointer-events-auto flex items-center gap-1">
            <button
              type="button"
              onClick={() => {
                setActiveCol(1);
                cycleSort(1);
              }}
              title="Cycle groups sort mode (s)"
              className={`cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] whitespace-nowrap transition-colors hover:bg-[#6272a4] ${
                activeCol === 1 ? 'text-[#8be9fd]' : 'text-[#dce4f7]'
              }`}
            >
              [s] {groupSort} {sortArrow(groupSortDesc)}
            </button>
            <button
              type="button"
              onClick={() => {
                setActiveCol(1);
                toggleSortOrder(1);
              }}
              title="Toggle groups sort order (o)"
              className="cursor-pointer bg-[#44475a] px-1.5 py-0 text-[11px] text-[#a0aed6] transition-colors hover:bg-[#6272a4] hover:text-[#ffffff]"
            >
              [o]
            </button>
          </div>

          {status && (
            <div
              title={status.text}
              className={`pointer-events-auto max-w-[60%] truncate bg-[#44475a] px-2 py-0 text-[11px] ${
                status.isError ? 'text-[#ff5555]' : 'text-[#50fa7b]'
              }`}
            >
              {status.text}
            </div>
          )}
        </div>

        {/* Section header divider */}
        <div className="flex shrink-0 items-center gap-2 px-2.5 pt-3 pb-1 text-[11px] text-[#dce4f7] select-none">
          <span className="whitespace-nowrap">{groupTitle}</span>
          <span className="h-px flex-1 bg-[#44475a]" />
        </div>

        {/* Groups list */}
        <div ref={groupListRef} className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-1">
          {filteredGroups.length === 0 ? (
            <div className="px-1.5 py-1 text-xs">
              {loading ? (
                <span className="text-[#a0aed6]">loading…</span>
              ) : error ? (
                <span className="text-[#ff5555]">error: {error}</span>
              ) : !loaded ? (
                <span className="text-[#a0aed6]">click Refresh to load</span>
              ) : (
                <span className="text-[#a0aed6]">
                  {filtering ? 'no matching groups' : 'no groups'}
                </span>
              )}
            </div>
          ) : (
            filteredGroups.map((group, index) => {
              const selected = index === groupFocusIndex;
              const name = (group.Name ?? '').trim() || group.JID || 'group';
              const last4 = manageLastFour(group.JID);
              return (
                <button
                  key={group.JID}
                  type="button"
                  data-group-idx={index}
                  onClick={() => {
                    setActiveCol(1);
                    setSelectedGroupJID(group.JID);
                  }}
                  onDoubleClick={() => {
                    setActiveCol(1);
                    setSelectedGroupJID(group.JID);
                    void openNotesModal();
                  }}
                  className={`flex w-full cursor-pointer items-center justify-between gap-2 px-1.5 py-0.5 text-left text-xs transition-colors ${
                    selected && activeCol === 1
                      ? 'bg-[#44475a]/70 text-[#ffffff]'
                      : selected
                        ? 'bg-[#44475a]/35 text-[#dce4f7]'
                        : 'text-[#ffffff] hover:bg-[#44475a]/30'
                  }`}
                >
                  <span className="flex min-w-0 items-center">
                    <span
                      className={`mr-1.5 shrink-0 select-none ${
                        selected && activeCol === 1
                          ? 'text-[#8be9fd]'
                          : selected
                            ? 'text-[#a0aed6]'
                            : 'text-transparent'
                      }`}
                    >
                      {selected && activeCol === 1 ? '▌' : '·'}
                    </span>
                    <span className="truncate" title={name}>
                      {name}
                    </span>
                    {last4 && (
                      <span className="ml-1 shrink-0 text-[11px] text-[#a0aed6]">#{last4}</span>
                    )}
                  </span>

                  <span className="flex shrink-0 items-center gap-1.5 text-[11px] whitespace-nowrap">
                    {group.NotesChars > 0 && (
                      <span className="text-[#8be9fd]" title={`Notes: ${group.NotesChars} chars`}>
                        ▤{formatManageNotesChars(group.NotesChars)}
                      </span>
                    )}
                    {group.Unlocked ? (
                      <span className="text-[#50fa7b]">● open</span>
                    ) : (
                      <span className="text-[#dce4f7]">○ locked</span>
                    )}
                  </span>
                </button>
              );
            })
          )}
        </div>

        {/* Groups bottom actions */}
        <div className="flex shrink-0 items-center justify-end gap-1.5 border-t border-[#44475a]/60 px-2 py-1.5">
          <button
            type="button"
            disabled={!selectedGroup}
            onClick={() => void openNotesModal()}
            className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#8be9fd] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
          >
            [n] Notes
          </button>
          <button
            type="button"
            disabled={busyAction || !selectedGroup}
            onClick={() => void handleToggleGroup()}
            className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#50fa7b] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
          >
            [Space] {selectedGroup?.Unlocked ? 'Lock' : 'Unlock'}
          </button>
        </div>
      </section>

      {/* Full-Screen Group Notes Modal */}
      {notes.open && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-[#282a36]/90 p-4"
          role="dialog"
          aria-modal="true"
          aria-label={`Group Notes · ${notes.groupName}`}
        >
          <div className="relative flex h-full w-full flex-col border border-[#bd93f9] bg-[#282a36] shadow-2xl">
            {/* Title pill on top border */}
            <div className="absolute -top-2.5 left-3 flex items-center gap-2">
              <span className="bg-[#44475a] px-2 py-0 text-[11px] font-medium text-[#dce4f7]">
                Group Notes · {notes.groupName}
              </span>
            </div>

            {/* Modal header bar */}
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-[#44475a] px-3 pt-3.5 pb-2 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[#dce4f7]">Ctrl+S save · Ctrl+X clear · Esc close</span>
                {(notes.status?.text || notes.updated) && (
                  <span
                    className={
                      notes.status
                        ? notes.status.isError
                          ? 'text-[#ff5555]'
                          : 'text-[#50fa7b]'
                        : 'text-[#50fa7b]'
                    }
                  >
                    {notes.status?.text || `updated ${notes.updated}`}
                  </span>
                )}
                {notesDirty && <span className="font-medium text-[#ffb86c]">* unsaved</span>}
              </div>

              <div className="flex items-center gap-1.5">
                <span
                  className={`mr-1 text-[11px] ${
                    notesCharCount > MAX_GROUP_NOTES_CHARS
                      ? 'text-[#ff5555]'
                      : notesCharCount > MAX_GROUP_NOTES_CHARS * 0.9
                        ? 'text-[#ffb86c]'
                        : 'text-[#a0aed6]'
                  }`}
                >
                  {notesCharCount} / {MAX_GROUP_NOTES_CHARS} chars
                </span>
                <button
                  type="button"
                  disabled={notes.loading || notes.saving || notes.clearing}
                  onClick={() => void handleSaveNotes()}
                  className={`cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40 ${
                    notesDirty ? 'text-[#50fa7b]' : 'text-[#dce4f7]'
                  }`}
                >
                  [Ctrl+S] Save
                </button>
                <button
                  type="button"
                  disabled={notes.loading || notes.saving || notes.clearing}
                  onClick={() => void handleClearNotes()}
                  className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#ff5555] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  [Ctrl+X] Clear
                </button>
                <button
                  type="button"
                  onClick={handleCloseNotes}
                  className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#dce4f7] transition-colors hover:bg-[#6272a4]"
                >
                  [Esc] Close
                </button>
              </div>
            </div>

            {/* Line-numbered monospace editor */}
            <div className="relative flex min-h-0 flex-1 overflow-hidden">
              <div
                ref={notesGutterRef}
                aria-hidden="true"
                className="w-12 shrink-0 overflow-hidden border-r border-[#44475a] bg-[#282a36] py-2 pr-2 text-right font-mono text-[13px] leading-[1.45] text-[#a0aed6] select-none"
              >
                {notesLineNumbers.map((lineNo) => (
                  <div key={lineNo}>{lineNo}</div>
                ))}
              </div>
              <textarea
                ref={notesTextareaRef}
                value={notes.content}
                disabled={notes.loading}
                onChange={(e) => {
                  const value = e.target.value.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
                  setNotes((prev) => ({
                    ...prev,
                    content: value,
                    status: prev.status?.text.startsWith('⚠') ? null : prev.status,
                  }));
                }}
                onScroll={(e) => {
                  if (notesGutterRef.current) {
                    notesGutterRef.current.scrollTop = e.currentTarget.scrollTop;
                  }
                }}
                spellCheck={false}
                wrap="off"
                placeholder={notes.loading ? 'loading…' : 'Write shared group notes (markdown)…'}
                className="min-h-0 flex-1 resize-none overflow-auto bg-[#282a36] px-3 py-2 font-mono text-[13px] leading-[1.45] text-[#ffffff] outline-none placeholder:text-[#a0aed6] disabled:opacity-60"
              />
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
