import { useCallback, useEffect, useRef, useState } from "react";
import {
  X,
  Trash2,
  CheckCircle2,
  Circle,
  Pencil,
  Eye,
  Clock,
  History,
  ArrowRightLeft,
  PlusCircle,
  RotateCcw,
} from "lucide-react";
import Markdown from "react-markdown";
import {
  api,
  type Ticket,
  type TicketEvent,
  type Project,
  type Team,
  type Subtask,
} from "../api/client";
import {
  formatRelativeTime,
  formatShortTimestamp,
  formatTimestamp,
} from "../utils/time";
import { useNow } from "../utils/useNow";

const STATUSES = ["todo", "in_progress", "done"];
const PRIORITIES = ["urgent", "high", "medium", "low"];

const STATUS_LABELS: Record<string, string> = {
  todo: "Todo",
  in_progress: "In Progress",
  done: "Done",
};

const STATUS_BADGE_STYLES: Record<string, string> = {
  todo: "bg-slate-500/20 text-slate-300",
  in_progress: "bg-blue-500/20 text-blue-400",
  done: "bg-green-500/20 text-green-400",
};

const PRIORITY_BADGE_STYLES: Record<string, string> = {
  urgent: "bg-red-500/20 text-red-400",
  high: "bg-orange-500/20 text-orange-400",
  medium: "bg-yellow-500/20 text-yellow-400",
  low: "bg-green-500/20 text-green-400",
};

const FIELD_LABELS: Record<string, string> = {
  title: "title",
  description: "description",
  priority: "priority",
  dueDate: "due date",
  team: "team",
  labels: "labels",
  blockedBy: "dependencies",
};

function StatusChip({ status }: { status: string }) {
  return (
    <span
      className={`inline-flex items-center px-1.5 py-0.5 rounded text-[11px] font-medium ${
        STATUS_BADGE_STYLES[status] || "bg-slate-700 text-slate-300"
      }`}
    >
      {STATUS_LABELS[status] || status}
    </span>
  );
}

function PriorityChip({ priority }: { priority: string }) {
  return (
    <span
      className={`inline-flex items-center px-1.5 py-0.5 rounded text-[11px] font-medium capitalize ${
        PRIORITY_BADGE_STYLES[priority] || "bg-slate-700 text-slate-300"
      }`}
    >
      {priority}
    </span>
  );
}

function EventIcon({ eventType }: { eventType: string }) {
  switch (eventType) {
    case "created":
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 ring-4 ring-slate-900">
          <PlusCircle className="w-3 h-3" />
        </span>
      );
    case "moved":
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-blue-500/15 text-blue-400 ring-4 ring-slate-900">
          <ArrowRightLeft className="w-3 h-3" />
        </span>
      );
    case "subtask_added":
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-slate-700/70 text-slate-300 ring-4 ring-slate-900">
          <Circle className="w-3 h-3" />
        </span>
      );
    case "subtask_completed":
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-green-500/15 text-green-400 ring-4 ring-slate-900">
          <CheckCircle2 className="w-3 h-3" />
        </span>
      );
    case "subtask_reopened":
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-yellow-500/15 text-yellow-400 ring-4 ring-slate-900">
          <RotateCcw className="w-3 h-3" />
        </span>
      );
    case "subtask_deleted":
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-red-500/15 text-red-400 ring-4 ring-slate-900">
          <Trash2 className="w-3 h-3" />
        </span>
      );
    default:
      return (
        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-slate-700/80 text-slate-300 ring-4 ring-slate-900">
          <Pencil className="w-2.5 h-2.5" />
        </span>
      );
  }
}

function EventDescription({ event }: { event: TicketEvent }) {
  if (event.eventType === "created") {
    return (
      <span className="flex flex-wrap items-center gap-1.5 text-xs text-slate-300 break-words">
        Created in <StatusChip status={event.newValue || "todo"} />
      </span>
    );
  }

  if (event.eventType === "moved") {
    return (
      <span className="flex flex-wrap items-center gap-1.5 text-xs text-slate-300 break-words">
        Moved from <StatusChip status={event.oldValue || ""} />
        <span className="text-slate-600">→</span>
        <StatusChip status={event.newValue || ""} />
      </span>
    );
  }

  if (event.eventType === "subtask_added") {
    return (
      <span className="text-xs text-slate-300 break-words">
        Added subtask <span className="text-slate-100 font-medium">{event.newValue}</span>
      </span>
    );
  }

  if (event.eventType === "subtask_completed") {
    return (
      <span className="text-xs text-slate-300 break-words">
        Completed subtask <span className="text-slate-100 font-medium">{event.newValue}</span>
      </span>
    );
  }

  if (event.eventType === "subtask_reopened") {
    return (
      <span className="text-xs text-slate-300 break-words">
        Reopened subtask <span className="text-slate-100 font-medium">{event.newValue}</span>
      </span>
    );
  }

  if (event.eventType === "subtask_deleted") {
    return (
      <span className="text-xs text-slate-300 break-words">
        Removed subtask <span className="text-slate-400 line-through">{event.oldValue}</span>
      </span>
    );
  }

  if (event.field === "priority") {
    return (
      <span className="flex flex-wrap items-center gap-1.5 text-xs text-slate-300 break-words">
        Changed priority from <PriorityChip priority={event.oldValue || ""} />
        <span className="text-slate-600">→</span>
        <PriorityChip priority={event.newValue || ""} />
      </span>
    );
  }

  if (event.field === "description") {
    return <span className="text-xs text-slate-300">Updated description</span>;
  }

  const label = FIELD_LABELS[event.field || ""] || event.field || "ticket";
  if (!event.oldValue && event.newValue) {
    return (
      <span className="text-xs text-slate-300 break-words">
        Set {label} to <span className="text-slate-100 font-medium">{event.newValue}</span>
      </span>
    );
  }
  if (event.oldValue && !event.newValue) {
    return (
      <span className="text-xs text-slate-300 break-words">
        Cleared {label}{" "}
        <span className="text-slate-500">({event.oldValue})</span>
      </span>
    );
  }
  return (
    <span className="text-xs text-slate-300 break-words">
      Changed {label} from{" "}
      <span className="text-slate-400">{event.oldValue}</span>{" "}
      <span className="text-slate-600">→</span>{" "}
      <span className="text-slate-100 font-medium">{event.newValue}</span>
    </span>
  );
}

export default function TicketPanel({
  ticket,
  projects,
  teams,
  onClose,
  onUpdate,
  onDelete,
  onChanged,
}: {
  ticket: Ticket;
  projects: Project[];
  teams: Team[];
  onClose: () => void;
  onUpdate: (id: string, data: Partial<Ticket>) => Promise<Ticket>;
  onDelete: (id: string) => Promise<void> | void;
  onChanged?: () => void;
}) {
  const [currentTicket, setCurrentTicket] = useState<Ticket>(ticket);
  const [title, setTitle] = useState(ticket.title);
  const [description, setDescription] = useState(ticket.description || "");
  const [status, setStatus] = useState(ticket.status);
  const [priority, setPriority] = useState(ticket.priority);
  const [dueDate, setDueDate] = useState(
    ticket.dueDate ? ticket.dueDate.slice(0, 10) : ""
  );
  const [teamId, setTeamId] = useState(ticket.teamId || "");
  const [subtasks, setSubtasks] = useState<Subtask[]>(ticket.subtasks || []);
  const [history, setHistory] = useState<TicketEvent[]>(ticket.history || []);
  const [historyLoading, setHistoryLoading] = useState(!ticket.history);
  const [historyError, setHistoryError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [subtaskBusy, setSubtaskBusy] = useState(false);
  const [newSubtask, setNewSubtask] = useState("");
  const [descMode, setDescMode] = useState<"preview" | "write">(
    ticket.description ? "preview" : "write"
  );
  const now = useNow();

  const origDue = currentTicket.dueDate ? currentTicket.dueDate.slice(0, 10) : "";
  const origTeam = currentTicket.teamId || "";
  const isDirty =
    title !== currentTicket.title ||
    description !== (currentTicket.description || "") ||
    status !== currentTicket.status ||
    priority !== currentTicket.priority ||
    dueDate !== origDue ||
    teamId !== origTeam;

  const isDirtyRef = useRef(isDirty);
  useEffect(() => {
    isDirtyRef.current = isDirty;
  }, [isDirty]);

  const applyFreshTicket = useCallback((fresh: Ticket, syncForm: boolean) => {
    setCurrentTicket(fresh);
    setSubtasks(fresh.subtasks || []);
    setHistory(fresh.history || []);
    if (syncForm) {
      setTitle(fresh.title);
      setDescription(fresh.description || "");
      setStatus(fresh.status);
      setPriority(fresh.priority);
      setDueDate(fresh.dueDate ? fresh.dueDate.slice(0, 10) : "");
      setTeamId(fresh.teamId || "");
      setDescMode(fresh.description ? "preview" : "write");
    }
  }, []);

  const refreshTicket = useCallback(async () => {
    try {
      const fresh = await api.tickets.get(ticket.id);
      applyFreshTicket(fresh, !isDirtyRef.current);
      setHistoryError(null);
    } catch (err) {
      setHistoryError(
        err instanceof Error ? err.message : "Failed to load activity history."
      );
    } finally {
      setHistoryLoading(false);
    }
  }, [ticket.id, applyFreshTicket]);

  useEffect(() => {
    let cancelled = false;
    api.tickets
      .get(ticket.id)
      .then((fresh) => {
        if (cancelled) return;
        applyFreshTicket(fresh, !isDirtyRef.current);
        setHistoryError(null);
      })
      .catch((err) => {
        if (cancelled) return;
        setHistoryError(
          err instanceof Error ? err.message : "Failed to load activity history."
        );
      })
      .finally(() => {
        if (!cancelled) {
          setHistoryLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [ticket.id, applyFreshTicket]);

  const handleSave = async () => {
    if (saving) return;
    if (!title.trim()) {
      setActionError("Title cannot be empty.");
      return;
    }

    const payload: Partial<Ticket> = {};
    if (title !== currentTicket.title) payload.title = title;
    if (description !== (currentTicket.description || "")) payload.description = description;
    if (status !== currentTicket.status) payload.status = status;
    if (priority !== currentTicket.priority) payload.priority = priority;
    if (dueDate !== origDue) payload.dueDate = dueDate;
    if (teamId !== origTeam) payload.teamId = teamId;

    setSaving(true);
    setActionError(null);
    try {
      const updated = await onUpdate(ticket.id, payload);
      setCurrentTicket(updated);
      setSubtasks(updated.subtasks || []);
      setHistory(updated.history || []);
      setHistoryError(null);
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Failed to save changes."
      );
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (deleting) return;
    setDeleting(true);
    setActionError(null);
    try {
      await onDelete(ticket.id);
      onClose();
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Failed to delete ticket."
      );
      setDeleting(false);
    }
  };

  const handleAddSubtask = async (e: React.FormEvent) => {
    e.preventDefault();
    if (subtaskBusy || !newSubtask.trim()) return;
    setSubtaskBusy(true);
    setActionError(null);
    try {
      const sub = await api.tickets.addSubtask(ticket.id, newSubtask.trim());
      setSubtasks((prev) => [...prev, sub]);
      setNewSubtask("");
      await refreshTicket();
      onChanged?.();
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Failed to add subtask."
      );
    } finally {
      setSubtaskBusy(false);
    }
  };

  const handleToggleSubtask = async (id: string) => {
    if (subtaskBusy) return;
    setSubtaskBusy(true);
    setActionError(null);
    try {
      const updated = await api.subtasks.toggle(id);
      setSubtasks((prev) => prev.map((s) => (s.id === id ? updated : s)));
      await refreshTicket();
      onChanged?.();
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Failed to toggle subtask."
      );
    } finally {
      setSubtaskBusy(false);
    }
  };

  const handleDeleteSubtask = async (id: string) => {
    if (subtaskBusy) return;
    setSubtaskBusy(true);
    setActionError(null);
    try {
      await api.subtasks.delete(id);
      setSubtasks((prev) => prev.filter((s) => s.id !== id));
      await refreshTicket();
      onChanged?.();
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Failed to delete subtask."
      );
    } finally {
      setSubtaskBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <div className="absolute inset-0 bg-black/40" onClick={onClose} />
      <div className="relative w-full max-w-xl bg-slate-900 border-l border-slate-700 overflow-y-auto">
        <div className="sticky top-0 z-10 bg-slate-900 border-b border-slate-800 px-6 py-4 flex items-center justify-between">
          <span className="text-xs font-mono text-slate-500">
            {currentTicket.projectPrefix}-{currentTicket.number}
          </span>
          <div className="flex items-center gap-2">
            <button
              onClick={handleDelete}
              disabled={deleting}
              className="text-slate-500 hover:text-red-400 disabled:opacity-50 transition-colors"
            >
              <Trash2 className="w-4 h-4" />
            </button>
            <button
              onClick={onClose}
              className="text-slate-500 hover:text-slate-300 transition-colors"
            >
              <X className="w-5 h-5" />
            </button>
          </div>
        </div>

        <div className="p-6 space-y-6">
          {actionError && (
            <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-300">
              {actionError}
            </div>
          )}

          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            className="w-full bg-transparent text-lg font-semibold text-white focus:outline-none"
          />

          <div>
            <div className="flex items-center gap-1 mb-1.5">
              <button
                type="button"
                onClick={() => setDescMode("write")}
                className={`inline-flex items-center gap-1 px-2 py-1 text-xs rounded-md transition-colors ${
                  descMode === "write"
                    ? "bg-slate-700 text-white"
                    : "text-slate-500 hover:text-slate-300"
                }`}
              >
                <Pencil className="w-3 h-3" />
                Write
              </button>
              <button
                type="button"
                onClick={() => setDescMode("preview")}
                className={`inline-flex items-center gap-1 px-2 py-1 text-xs rounded-md transition-colors ${
                  descMode === "preview"
                    ? "bg-slate-700 text-white"
                    : "text-slate-500 hover:text-slate-300"
                }`}
              >
                <Eye className="w-3 h-3" />
                Preview
              </button>
            </div>
            {descMode === "write" ? (
              <textarea
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                rows={8}
                placeholder="Add a description (supports markdown)…"
                className="w-full bg-slate-800/50 border border-slate-700 rounded-lg px-3 py-2 text-sm text-slate-300 placeholder-slate-600 focus:outline-none focus:ring-1 focus:ring-blue-500 resize-y font-mono min-h-[10.5rem]"
              />
            ) : description ? (
              <div className="prose-card bg-slate-800/50 border border-slate-700 rounded-lg px-3 py-2 min-h-[10.5rem] overflow-y-auto">
                <Markdown>{description}</Markdown>
              </div>
            ) : (
              <div
                onClick={() => setDescMode("write")}
                className="bg-slate-800/50 border border-slate-700 rounded-lg px-3 py-2 min-h-[10.5rem] text-sm text-slate-600 cursor-text"
              >
                Add a description…
              </div>
            )}
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div>
              <label className="block text-xs font-medium text-slate-500 mb-1.5">
                Status
              </label>
              <select
                value={status}
                onChange={(e) => setStatus(e.target.value)}
                className="w-full bg-slate-800 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white focus:outline-none focus:ring-1 focus:ring-blue-500"
              >
                {STATUSES.map((s) => (
                  <option key={s} value={s}>
                    {STATUS_LABELS[s]}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-500 mb-1.5">
                Priority
              </label>
              <select
                value={priority}
                onChange={(e) => setPriority(e.target.value)}
                className="w-full bg-slate-800 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white focus:outline-none focus:ring-1 focus:ring-blue-500 capitalize"
              >
                {PRIORITIES.map((p) => (
                  <option key={p} value={p}>
                    {p}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-500 mb-1.5">
                Due Date
              </label>
              <input
                type="date"
                value={dueDate}
                onChange={(e) => setDueDate(e.target.value)}
                className="w-full bg-slate-800 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white focus:outline-none focus:ring-1 focus:ring-blue-500"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-500 mb-1.5">
                Team
              </label>
              <select
                value={teamId}
                onChange={(e) => setTeamId(e.target.value)}
                className="w-full bg-slate-800 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white focus:outline-none focus:ring-1 focus:ring-blue-500"
              >
                <option value="">None</option>
                {teams.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-500 mb-1.5">
                Project
              </label>
              <div className="text-sm text-slate-400 px-3 py-2">
                {projects.find((p) => p.id === currentTicket.projectId)?.name || "—"}
              </div>
            </div>
          </div>

          <div className="rounded-lg bg-slate-800/40 border border-slate-800 px-3.5 py-2.5 grid grid-cols-2 gap-3">
            <div title={formatTimestamp(currentTicket.createdAt)}>
              <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 uppercase tracking-wider mb-0.5">
                <Clock className="w-3 h-3" />
                Created
              </div>
              <div className="text-xs text-slate-200">
                {formatShortTimestamp(currentTicket.createdAt, now)}
              </div>
              <div className="text-[11px] text-slate-500">
                {formatRelativeTime(currentTicket.createdAt, now)}
              </div>
            </div>
            <div title={formatTimestamp(currentTicket.updatedAt)}>
              <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 uppercase tracking-wider mb-0.5">
                <Clock className="w-3 h-3" />
                Last Updated
              </div>
              <div className="text-xs text-slate-200">
                {formatShortTimestamp(currentTicket.updatedAt, now)}
              </div>
              <div className="text-[11px] text-slate-500">
                {formatRelativeTime(currentTicket.updatedAt, now)}
              </div>
            </div>
          </div>

          {isDirty && (
            <button
              onClick={handleSave}
              disabled={saving}
              className="w-full px-4 py-2 text-sm font-medium bg-blue-600 hover:bg-blue-500 disabled:opacity-50 text-white rounded-lg transition-colors"
            >
              {saving ? "Saving…" : "Save Changes"}
            </button>
          )}

          <div>
            <h4 className="text-xs font-medium text-slate-500 uppercase tracking-wider mb-3">
              Subtasks
            </h4>
            <div className="space-y-1.5">
              {subtasks.map((sub) => (
                <div
                  key={sub.id}
                  className="flex items-center gap-2.5 group px-2 py-1.5 rounded-md hover:bg-slate-800/50"
                >
                  <button
                    onClick={() => handleToggleSubtask(sub.id)}
                    className="shrink-0"
                  >
                    {sub.completed ? (
                      <CheckCircle2 className="w-4 h-4 text-green-500" />
                    ) : (
                      <Circle className="w-4 h-4 text-slate-600" />
                    )}
                  </button>
                  <span
                    className={`flex-1 text-sm ${
                      sub.completed
                        ? "text-slate-600 line-through"
                        : "text-slate-300"
                    }`}
                  >
                    {sub.title}
                  </span>
                  <button
                    onClick={() => handleDeleteSubtask(sub.id)}
                    className="opacity-0 group-hover:opacity-100 text-slate-600 hover:text-red-400 transition-all"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))}
            </div>
            <form onSubmit={handleAddSubtask} className="mt-2 flex gap-2">
              <input
                value={newSubtask}
                onChange={(e) => setNewSubtask(e.target.value)}
                placeholder="Add subtask…"
                className="flex-1 bg-slate-800 border border-slate-700 rounded-lg px-3 py-1.5 text-sm text-white placeholder-slate-600 focus:outline-none focus:ring-1 focus:ring-blue-500"
              />
              <button
                type="submit"
                className="px-3 py-1.5 text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-300 rounded-lg border border-slate-700 transition-colors"
              >
                Add
              </button>
            </form>
          </div>

          <div className="border-t border-slate-800 pt-5">
            <div className="flex items-center gap-2 mb-4">
              <History className="w-3.5 h-3.5 text-slate-500" />
              <h4 className="text-xs font-medium text-slate-500 uppercase tracking-wider">
                Activity
              </h4>
              <span className="text-[11px] font-medium text-slate-400 bg-slate-800 px-1.5 py-0.5 rounded-full">
                {history.length}
              </span>
            </div>

            {historyLoading ? (
              <p className="text-xs text-slate-600">Loading activity…</p>
            ) : historyError ? (
              <p className="text-xs text-red-400">{historyError}</p>
            ) : history.length === 0 ? (
              <p className="text-xs text-slate-600">No activity recorded yet.</p>
            ) : (
              <ol className="relative space-y-4">
                {history.map((ev, idx) => (
                  <li key={ev.id} className="relative flex gap-3">
                    {idx < history.length - 1 && (
                      <span className="absolute left-[9px] top-6 bottom-[-1rem] w-px bg-slate-800" />
                    )}
                    <div className="relative z-10 shrink-0 mt-0.5">
                      <EventIcon eventType={ev.eventType} />
                    </div>
                    <div className="flex-1 min-w-0">
                      <EventDescription event={ev} />
                      <div
                        className="mt-0.5 text-[11px] text-slate-500"
                        title={formatTimestamp(ev.createdAt)}
                      >
                        {formatShortTimestamp(ev.createdAt, now)} ·{" "}
                        {formatRelativeTime(ev.createdAt, now)}
                      </div>
                    </div>
                  </li>
                ))}
              </ol>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
