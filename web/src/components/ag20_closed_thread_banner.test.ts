import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import type { Message, ThreadDetailResponse } from '../contract/schema';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-1',
    root_id: 'root-ag20',
    board_path: '.guard/board/root-ag20.md',
    type: 'verify',
    from: { mode: 'dev', session_id: 'dev-01' },
    to: { mode: 'test' },
    summary: '미처리 검증 요청',
    status: 'pending_approval',
    created_at: '2026-12-24T05:00:00Z',
    updated_at: '2026-12-24T05:00:00Z',
    ...overrides,
  };
}

function makeThread(overrides: Partial<ThreadDetailResponse> = {}): ThreadDetailResponse {
  return {
    root_id: 'root-ag20',
    subject: 'AG-20 종료 스레드 테스트',
    thread_status: 'closed',
    board_path: '.guard/board/root-ag20.md',
    board_markdown: '# Board',
    git_diff_stat: { available: false },
    sender_violations: {},
    messages: [],
    ...overrides,
  };
}

function mountPane(thread: ThreadDetailResponse) {
  return mount(ThreadDetailPane, {
    props: {
      thread,
      sessions: [],
      loading: false,
      error: null,
      actionPendingId: null,
      presets: [],
    },
  });
}

describe('AG-20 ThreadDetailPane.vue — Closed Thread Pending Banner & Reopen Action', () => {
  it('shows warning banner with exact pending count and emits reopenThread when closed thread has untouched pending_approval messages (including legacy pending status)', async () => {
    const wrapper = mountPane(
      makeThread({
        thread_status: 'closed',
        messages: [
          makeMessage({ id: 'm1', status: 'pending_approval' }),
          makeMessage({ id: 'm2', status: 'pending' }), // legacy status normalized to pending_approval
          makeMessage({ id: 'm3', status: 'sent' }),
          makeMessage({ id: 'm4', status: 'rejected' }),
        ],
      }),
    );

    const text = wrapper.text();
    expect(text).toContain('이 스레드는 종료 상태이며 미처리 승인 대기 핸드오프 2건이 있습니다.');
    expect(wrapper.html()).toContain('border-status-wait-border');
    expect(wrapper.html()).toContain('bg-status-wait-bg');

    // Find the banner's reopen button and trigger it
    const banner = wrapper.find('.border-status-wait-border.bg-status-wait-bg');
    expect(banner.exists()).toBe(true);
    const reopenBtn = banner.findAll('button').find((b) => b.text().includes('다시 열기'));
    expect(reopenBtn).toBeDefined();

    await reopenBtn!.trigger('click');
    expect(wrapper.emitted('reopenThread')).toEqual([['root-ag20']]);
    wrapper.unmount();
  });

  it('does NOT show closed-pending banner when closed thread has 0 pending_approval messages', () => {
    const wrapper = mountPane(
      makeThread({
        thread_status: 'closed',
        messages: [
          makeMessage({ id: 'm1', status: 'sent' }),
          makeMessage({ id: 'm2', status: 'rejected' }),
        ],
      }),
    );

    expect(wrapper.text()).not.toContain('미처리 승인 대기 핸드오프');
    wrapper.unmount();
  });

  it('does NOT show closed-pending banner on an open thread with pending_approval messages, and reacts dynamically when thread_status toggles closed <-> open', async () => {
    const msgs = [makeMessage({ id: 'm1', status: 'pending_approval' })];
    const wrapper = mountPane(makeThread({ thread_status: 'open', messages: msgs }));

    expect(wrapper.text()).not.toContain('이 스레드는 종료 상태이며 미처리 승인 대기 핸드오프');

    // Transition to closed -> banner appears
    await wrapper.setProps({ thread: makeThread({ thread_status: 'closed', messages: msgs }) });
    expect(wrapper.text()).toContain('이 스레드는 종료 상태이며 미처리 승인 대기 핸드오프 1건이 있습니다.');

    // Transition back to open -> banner disappears
    await wrapper.setProps({ thread: makeThread({ thread_status: 'open', messages: msgs }) });
    expect(wrapper.text()).not.toContain('이 스레드는 종료 상태이며 미처리 승인 대기 핸드오프');
    wrapper.unmount();
  });
});
