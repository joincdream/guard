<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileCode2,
  FileDiff,
  ShieldAlert,
  ShieldCheck,
} from 'lucide-vue-next';
import type {
  GitDiffPanelEmits,
  GitDiffPanelProps,
} from '../../contract/components';
import type {
  ChangeAuditFile,
  ChangeAuditGroup,
  ChangeAuditRiskTag,
  ChangeAuditRole,
  ChangeAuditSummary,
  GitDiffFileStat,
  GitFileDiffResponse,
} from '../../contract/schema';
import EmptyState from '../ui/EmptyState.vue';
import UnifiedDiffView from './UnifiedDiffView.vue';

const props = defineProps<GitDiffPanelProps>();
const emit = defineEmits<GitDiffPanelEmits>();

const baseRef = ref<string>('');
const unrelatedOpen = ref<boolean>(false);
const expandedPaths = ref<Record<string, boolean>>({});
const diffCache = ref<Record<string, GitFileDiffResponse>>({});
const diffLoading = ref<Record<string, boolean>>({});
const diffErrors = ref<Record<string, string>>({});
let loadGen = 0;

function cacheKey(path: string, refName: string): string {
  return `${refName}::${path}`;
}

const effectiveAudit = computed<ChangeAuditSummary>(() => {
  if (props.audit) {
    return props.audit;
  }
  if (!props.diff.available) {
    return {
      available: false,
      has_targets: false,
      total_files: 0,
      in_targets_count: 0,
      out_of_targets_count: 0,
      high_risk_count: 0,
      total_additions: 0,
      total_deletions: 0,
      files: [],
    };
  }
  const rawStats: GitDiffFileStat[] =
    props.diff.file_stats && props.diff.file_stats.length > 0
      ? props.diff.file_stats
      : (props.diff.files ?? []).map((p): GitDiffFileStat => ({
          path: p,
          status: 'M',
          additions: 0,
          deletions: 0,
        }));

  let totalAdd = 0;
  let totalDel = 0;
  const files: ChangeAuditFile[] = [];
  const unrelatedUntracked: ChangeAuditFile[] = [];
  for (const st of rawStats) {
    const entry: ChangeAuditFile = {
      path: st.path,
      old_path: st.old_path,
      status: st.status,
      additions: st.additions,
      deletions: st.deletions,
      binary: st.binary,
      in_targets: true,
      group: 'in_targets',
      role: 'production',
    };
    if (st.status === '?') {
      unrelatedUntracked.push(entry);
      continue;
    }
    totalAdd += st.additions;
    totalDel += st.deletions;
    files.push(entry);
  }

  return {
    available: true,
    has_targets: false,
    total_files: files.length,
    in_targets_count: files.length,
    out_of_targets_count: 0,
    high_risk_count: 0,
    total_additions: totalAdd,
    total_deletions: totalDel,
    files,
    unrelated_untracked_count: unrelatedUntracked.length,
    unrelated_untracked_files: unrelatedUntracked,
  };
});

const unrelatedFiles = computed<ChangeAuditFile[]>(
  () => effectiveAudit.value.unrelated_untracked_files ?? [],
);

const unrelatedCount = computed<number>(
  () => effectiveAudit.value.unrelated_untracked_count ?? unrelatedFiles.value.length,
);

interface AuditGroupSection {
  id: ChangeAuditGroup;
  title: string;
  files: ChangeAuditFile[];
}

const groupedSections = computed<AuditGroupSection[]>(() => {
  const outOfTargets: ChangeAuditFile[] = [];
  const highRisk: ChangeAuditFile[] = [];
  const inTargets: ChangeAuditFile[] = [];

  for (const file of effectiveAudit.value.files) {
    if (file.group === 'out_of_targets') {
      outOfTargets.push(file);
    } else if (file.group === 'high_risk') {
      highRisk.push(file);
    } else {
      inTargets.push(file);
    }
  }

  const sections: AuditGroupSection[] = [];
  if (outOfTargets.length > 0) {
    sections.push({
      id: 'out_of_targets',
      title: '범위 외 변경 (Out of Targets)',
      files: outOfTargets,
    });
  }
  if (highRisk.length > 0) {
    sections.push({
      id: 'high_risk',
      title: '민감 경계 (High-Risk Boundaries)',
      files: highRisk,
    });
  }
  if (inTargets.length > 0) {
    sections.push({
      id: 'in_targets',
      title: '허용 범위 구현 (In Targets)',
      files: inTargets,
    });
  }
  return sections;
});

async function fetchDiffForFile(path: string, force = false): Promise<void> {
  if (!props.loadFileDiff) {
    return;
  }
  const activeBase = baseRef.value;
  const key = cacheKey(path, activeBase);
  if (!force && (diffCache.value[key] || diffLoading.value[key])) {
    return;
  }

  const reqGen = loadGen;
  diffLoading.value = { ...diffLoading.value, [key]: true };
  if (diffErrors.value[key]) {
    const nextErrs = { ...diffErrors.value };
    delete nextErrs[key];
    diffErrors.value = nextErrs;
  }

  try {
    const res = await props.loadFileDiff(path, activeBase || undefined);
    if (reqGen !== loadGen) {
      return;
    }
    diffCache.value = { ...diffCache.value, [key]: res };
  } catch (err: unknown) {
    if (reqGen !== loadGen) {
      return;
    }
    const message =
      err instanceof Error && err.message.trim() !== ''
        ? err.message
        : '파일 Diff를 불러오지 못했습니다.';
    diffErrors.value = { ...diffErrors.value, [key]: message };
  } finally {
    if (reqGen === loadGen) {
      const nextLoading = { ...diffLoading.value };
      delete nextLoading[key];
      diffLoading.value = nextLoading;
    }
  }
}

function toggleFileRow(path: string): void {
  const next = !expandedPaths.value[path];
  expandedPaths.value = { ...expandedPaths.value, [path]: next };
  if (next) {
    void fetchDiffForFile(path);
  }
}

function setBaseRef(nextBase: string): void {
  if (baseRef.value === nextBase) {
    return;
  }
  loadGen += 1;
  baseRef.value = nextBase;
  diffCache.value = {};
  diffLoading.value = {};
  diffErrors.value = {};

  for (const [path, isOpen] of Object.entries(expandedPaths.value)) {
    if (isOpen) {
      void fetchDiffForFile(path, true);
    }
  }
}

const auditSignature = computed<string>(() => {
  const allFiles = [...effectiveAudit.value.files, ...unrelatedFiles.value];
  const fileSig = allFiles
    .map(
      (f) =>
        `${f.path}:${f.old_path ?? ''}:${f.status}:${f.additions}:${f.deletions}:${f.binary ? '1' : '0'}`,
    )
    .join('|');
  return `${props.diff.summary ?? ''}|${fileSig}`;
});

watch(auditSignature, (nextSig, prevSig) => {
  if (prevSig === undefined || nextSig === prevSig) {
    return;
  }
  loadGen += 1;
  diffCache.value = {};
  diffLoading.value = {};
  diffErrors.value = {};

  const validPaths = new Set([
    ...effectiveAudit.value.files.map((f) => f.path),
    ...unrelatedFiles.value.map((f) => f.path),
  ]);
  const nextExpanded: Record<string, boolean> = {};
  for (const [path, isOpen] of Object.entries(expandedPaths.value)) {
    if (isOpen && validPaths.has(path)) {
      nextExpanded[path] = true;
    }
  }
  expandedPaths.value = nextExpanded;

  for (const path of Object.keys(nextExpanded)) {
    void fetchDiffForFile(path, true);
  }
});

function statusBadgeClass(status: string): string {
  switch (status.toUpperCase()) {
    case 'A':
    case '?':
      return 'border-status-active-border bg-status-active-bg text-status-active';
    case 'D':
      return 'border-status-blocked-border bg-status-blocked-bg text-status-blocked';
    case 'R':
      return 'border-status-waiting-border bg-status-waiting-bg text-status-waiting';
    case 'M':
    default:
      return 'border-status-info-border bg-status-info-bg text-status-info';
  }
}

function riskTagLabel(tag: ChangeAuditRiskTag): string {
  switch (tag) {
    case 'contract':
      return 'contract';
    case 'policy':
      return 'policy';
    case 'tokens':
      return 'tokens';
    case 'dependency':
      return 'dependency';
    case 'test_deleted':
      return '테스트 삭제';
    case 'mass_deletion':
      return '대량 삭제';
    default:
      return tag;
  }
}

function roleLabel(role: ChangeAuditRole): string {
  switch (role) {
    case 'production':
      return 'prod';
    case 'test':
      return 'test';
    case 'docs':
      return 'docs';
    case 'config':
      return 'config';
    default:
      return role;
  }
}

function groupHeaderClass(id: ChangeAuditGroup): string {
  switch (id) {
    case 'out_of_targets':
      return 'text-status-blocked';
    case 'high_risk':
      return 'text-status-wait';
    case 'in_targets':
    default:
      return 'text-fg-secondary';
  }
}
</script>

<template>
  <EmptyState
    v-if="!diff.available && !effectiveAudit.available"
    title="Git Diff 정보를 사용할 수 없습니다"
    description="워크스페이스가 Git 저장소가 아니거나 diff 조회 시간이 초과되었습니다."
  />

  <EmptyState
    v-else-if="effectiveAudit.files.length === 0 && unrelatedCount === 0 && !diff.summary"
    title="커밋되지 않은 변경 사항이 없습니다"
    description="현재 워크스페이스는 깨끗한 상태입니다."
  />

  <div
    v-else
    class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4"
  >
    <!-- Top Audit Signal Bar -->
    <div class="flex flex-col gap-2.5 border-b border-border-subtle pb-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <FileDiff class="h-4 w-4 text-status-info" />
          <span class="text-section-title font-semibold text-fg-primary">
            변경 감사 (Change Audit)
          </span>

          <!-- Targets Scope Signal -->
          <span
            v-if="effectiveAudit.has_targets && effectiveAudit.out_of_targets_count > 0"
            class="inline-flex items-center gap-1 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-2 py-0.5 font-mono text-code font-semibold text-status-blocked"
          >
            <ShieldAlert class="h-3.5 w-3.5" />
            <span>범위 외 {{ effectiveAudit.out_of_targets_count }}건</span>
          </span>
          <span
            v-else-if="effectiveAudit.has_targets"
            class="inline-flex items-center gap-1 rounded-tag border border-status-active-border bg-status-active-bg px-2 py-0.5 font-mono text-code font-medium text-status-active"
          >
            <ShieldCheck class="h-3.5 w-3.5" />
            <span>범위 내 {{ effectiveAudit.in_targets_count }}/{{ effectiveAudit.total_files }}</span>
          </span>
          <span
            v-else
            class="rounded-tag border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-fg-muted"
          >
            Targets 미지정
          </span>

          <!-- Total Additions / Deletions -->
          <span class="inline-flex items-center gap-1.5 rounded-tag border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code">
            <span class="text-status-active">+{{ effectiveAudit.total_additions }}</span>
            <span class="text-fg-muted">/</span>
            <span class="text-status-blocked">-{{ effectiveAudit.total_deletions }}</span>
          </span>
        </div>

        <!-- Base Ref Toggle (HEAD vs HEAD~1) -->
        <div
          v-if="loadFileDiff"
          role="group"
          aria-label="Diff 기준 범위"
          class="inline-flex items-center rounded-control border border-border-subtle bg-canvas p-0.5"
        >
          <button
            type="button"
            class="cursor-pointer rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              baseRef === ''
                ? 'bg-surface text-fg-primary shadow-xs'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="baseRef === ''"
            @click="setBaseRef('')"
          >
            현재 작업(HEAD)
          </button>
          <button
            type="button"
            class="cursor-pointer rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              baseRef === 'HEAD~1'
                ? 'bg-surface text-fg-primary shadow-xs'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="baseRef === 'HEAD~1'"
            @click="setBaseRef('HEAD~1')"
          >
            직전 커밋 포함(HEAD~1)
          </button>
        </div>
      </div>

      <!-- Summary Line & Sensitive Risk Tags -->
      <div class="flex flex-wrap items-center gap-2">
        <span
          v-if="diff.summary"
          class="font-mono text-code text-fg-secondary"
        >
          {{ diff.summary }}
        </span>
        <span
          v-for="tag in effectiveAudit.risk_tags ?? []"
          :key="tag"
          class="inline-flex items-center gap-1 rounded-tag border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-wait"
        >
          <AlertTriangle class="h-3 w-3" />
          <span>{{ riskTagLabel(tag) }}</span>
        </span>
      </div>

      <!-- Verification Evidence Strip -->
      <div
        v-if="effectiveAudit.verification_evidence && effectiveAudit.verification_evidence.length > 0"
        class="flex flex-wrap items-center gap-1.5 pt-0.5"
      >
        <span class="text-code font-semibold text-fg-muted">검증 증거:</span>
        <span
          v-for="(ev, idx) in effectiveAudit.verification_evidence"
          :key="`${ev.category}-${ev.source}-${idx}`"
          class="inline-flex items-center gap-1 rounded-tag border px-1.5 py-0.5 font-mono text-code"
          :class="
            ev.status === 'passed'
              ? 'border-status-active-border bg-status-active-bg text-status-active'
              : 'border-border-subtle bg-canvas text-fg-secondary'
          "
          :title="ev.command || ev.label"
        >
          <CheckCircle2
            v-if="ev.status === 'passed'"
            class="h-3 w-3"
          />
          <span>{{ ev.label }}</span>
          <span class="text-fg-muted">({{ ev.source === 'session_log' ? '세션' : '보고' }})</span>
        </span>
      </div>
    </div>

    <!-- Notice when only unrelated untracked files exist -->
    <p
      v-if="effectiveAudit.files.length === 0 && unrelatedCount > 0"
      class="rounded-control border border-border-subtle bg-canvas px-3 py-2 text-meta text-fg-muted"
    >
      추적 중인 변경 파일은 없으며, 비연관 미추적(Untracked) 파일 {{ unrelatedCount }}건이 아래에 분리되어 있습니다.
    </p>

    <!-- 3-Tier Priority Grouped File List -->
    <div
      v-for="section in groupedSections"
      :key="section.id"
      class="flex flex-col gap-1.5"
    >
      <div class="flex items-center justify-between gap-2">
        <span
          class="text-code font-semibold"
          :class="groupHeaderClass(section.id)"
        >
          {{ section.title }} ({{ section.files.length }})
        </span>
      </div>

      <div class="flex flex-col gap-1.5">
        <div
          v-for="file in section.files"
          :key="file.path"
          class="overflow-hidden rounded-control border border-border-subtle bg-canvas"
        >
          <div class="flex flex-wrap items-center justify-between gap-2 px-2.5 py-2">
            <button
              type="button"
              class="flex min-w-0 flex-1 cursor-pointer flex-wrap items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-focus-ring"
              :aria-expanded="Boolean(expandedPaths[file.path])"
              @click="toggleFileRow(file.path)"
            >
              <ChevronDown
                v-if="expandedPaths[file.path]"
                class="h-3.5 w-3.5 shrink-0 text-fg-muted"
              />
              <ChevronRight
                v-else
                class="h-3.5 w-3.5 shrink-0 text-fg-muted"
              />
              <span
                class="w-5 shrink-0 rounded-tag border px-1 py-0.5 text-center font-mono text-code font-semibold"
                :class="statusBadgeClass(file.status)"
              >
                {{ file.status }}
              </span>
              <span
                class="min-w-0 truncate font-mono text-code text-fg-primary"
                :title="file.old_path ? `${file.old_path} → ${file.path}` : file.path"
              >
                <template v-if="file.old_path">{{ file.old_path }} → </template>{{ file.path }}
              </span>
              <span class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-muted">
                {{ roleLabel(file.role) }}
              </span>
              <span
                v-for="rtag in file.risk_tags ?? []"
                :key="rtag"
                class="rounded-tag border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 font-mono text-code text-status-wait"
              >
                {{ riskTagLabel(rtag) }}
              </span>
            </button>

            <div class="flex shrink-0 items-center gap-2">
              <span
                v-if="file.binary"
                class="font-mono text-code text-fg-muted"
              >
                binary
              </span>
              <span
                v-else
                class="inline-flex items-center gap-1 font-mono text-code"
              >
                <span class="text-status-active">+{{ file.additions }}</span>
                <span class="text-status-blocked">-{{ file.deletions }}</span>
              </span>
              <button
                v-if="file.status !== 'D'"
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-code text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                @click.stop="emit('openFile', file.path)"
              >
                <FileCode2 class="h-3 w-3" />
                <span>원문</span>
              </button>
            </div>
          </div>

          <div
            v-if="expandedPaths[file.path]"
            class="border-t border-border-subtle bg-surface p-2.5"
          >
            <UnifiedDiffView
              v-if="loadFileDiff"
              :diff="diffCache[cacheKey(file.path, baseRef)] ?? null"
              :loading="Boolean(diffLoading[cacheKey(file.path, baseRef)])"
              :error="diffErrors[cacheKey(file.path, baseRef)] ?? null"
              @retry="fetchDiffForFile(file.path, true)"
            />
            <p
              v-else
              class="px-2 py-1 text-meta text-fg-muted"
            >
              On-Demand Diff 로더가 연결되지 않았습니다.
            </p>
          </div>
        </div>
      </div>
    </div>

    <!-- Collapsible Unrelated Untracked Files Section (Collapsed by default) -->
    <div
      v-if="unrelatedCount > 0"
      class="overflow-hidden rounded-control border border-border-subtle bg-surface-subtle"
    >
      <button
        type="button"
        class="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
        :aria-expanded="unrelatedOpen"
        @click="unrelatedOpen = !unrelatedOpen"
      >
        <span class="inline-flex items-center gap-1.5 text-code font-medium text-fg-muted">
          <ChevronDown
            v-if="unrelatedOpen"
            class="h-3.5 w-3.5"
          />
          <ChevronRight
            v-else
            class="h-3.5 w-3.5"
          />
          <span>비연관 미추적(Untracked) 파일 {{ unrelatedCount }}건</span>
        </span>
        <span class="font-mono text-code text-fg-muted">
          {{ unrelatedOpen ? '접기' : '펼치기' }}
        </span>
      </button>

      <div
        v-if="unrelatedOpen"
        class="flex flex-col gap-1.5 border-t border-border-subtle bg-surface p-2.5"
      >
        <div
          v-for="file in unrelatedFiles"
          :key="file.path"
          class="overflow-hidden rounded-control border border-border-subtle bg-canvas"
        >
          <div class="flex flex-wrap items-center justify-between gap-2 px-2.5 py-2">
            <button
              type="button"
              class="flex min-w-0 flex-1 cursor-pointer flex-wrap items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-focus-ring"
              :aria-expanded="Boolean(expandedPaths[file.path])"
              @click="toggleFileRow(file.path)"
            >
              <ChevronDown
                v-if="expandedPaths[file.path]"
                class="h-3.5 w-3.5 shrink-0 text-fg-muted"
              />
              <ChevronRight
                v-else
                class="h-3.5 w-3.5 shrink-0 text-fg-muted"
              />
              <span
                class="w-5 shrink-0 rounded-tag border px-1 py-0.5 text-center font-mono text-code font-semibold"
                :class="statusBadgeClass(file.status)"
              >
                {{ file.status }}
              </span>
              <span
                class="min-w-0 truncate font-mono text-code text-fg-secondary"
                :title="file.path"
              >
                {{ file.path }}
              </span>
              <span class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-muted">
                {{ roleLabel(file.role) }}
              </span>
            </button>

            <div class="flex shrink-0 items-center gap-2">
              <span
                v-if="file.binary"
                class="font-mono text-code text-fg-muted"
              >
                binary
              </span>
              <span
                v-else
                class="inline-flex items-center gap-1 font-mono text-code text-fg-muted"
              >
                <span>+{{ file.additions }}</span>
              </span>
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-code text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                @click.stop="emit('openFile', file.path)"
              >
                <FileCode2 class="h-3 w-3" />
                <span>원문</span>
              </button>
            </div>
          </div>

          <div
            v-if="expandedPaths[file.path]"
            class="border-t border-border-subtle bg-surface p-2.5"
          >
            <UnifiedDiffView
              v-if="loadFileDiff"
              :diff="diffCache[cacheKey(file.path, baseRef)] ?? null"
              :loading="Boolean(diffLoading[cacheKey(file.path, baseRef)])"
              :error="diffErrors[cacheKey(file.path, baseRef)] ?? null"
              @retry="fetchDiffForFile(file.path, true)"
            />
            <p
              v-else
              class="px-2 py-1 text-meta text-fg-muted"
            >
              On-Demand Diff 로더가 연결되지 않았습니다.
            </p>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
