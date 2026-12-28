import type { Event } from 'nostr-tools';
import { describe, expect, it } from 'vitest';
import {
  buildPollResponseTemplate,
  isPollEvent,
  parsePollEvent,
  POLL_EVENT_KIND,
  POLL_RESPONSE_KIND,
  tallyPollResponses,
} from './poll';

const pollId = '1'.repeat(64);
const voterA = 'a'.repeat(64);
const voterB = 'b'.repeat(64);

function makePoll(overrides: Partial<Event> = {}): Event {
  return {
    id: pollId,
    pubkey: 'f'.repeat(64),
    created_at: 1000,
    kind: POLL_EVENT_KIND,
    content: 'Favorite fruit?',
    sig: '0'.repeat(128),
    tags: [
      ['option', 'opt1', 'Apple'],
      ['option', 'opt2', 'Banana'],
      ['relay', 'wss://relay1.example.com/'],
      ['relay', 'wss://relay2.example.com'],
      ['polltype', 'singlechoice'],
      ['endsAt', '2000'],
    ],
    ...overrides,
  };
}

function makeResponse(
  pubkey: string,
  created_at: number,
  options: string[],
  targetPollId = pollId,
): Event {
  return {
    id: `${pubkey.slice(0, 8)}-${created_at}`,
    pubkey,
    created_at,
    kind: POLL_RESPONSE_KIND,
    content: '',
    sig: '0'.repeat(128),
    tags: [['e', targetPollId], ...options.map((o) => ['response', o])],
  };
}

describe('NIP-88 poll parsing & tallying', () => {
  it('parses kind:1068 poll metadata and normalizes relays', () => {
    const ev = makePoll();
    expect(isPollEvent(ev)).toBe(true);
    const parsed = parsePollEvent(ev);
    expect(parsed).toEqual({
      id: pollId,
      pubkey: 'f'.repeat(64),
      createdAt: 1000,
      options: [
        { id: 'opt1', label: 'Apple' },
        { id: 'opt2', label: 'Banana' },
      ],
      pollType: 'singlechoice',
      endsAt: 2000,
      relays: ['wss://relay1.example.com', 'wss://relay2.example.com'],
    });
  });

  it('counts only each voter latest valid response before endsAt for singlechoice', () => {
    const poll = parsePollEvent(makePoll())!;
    const responses = [
      makeResponse(voterA, 1100, ['opt1']),
      // voterA changes vote to opt2 before endsAt
      makeResponse(voterA, 1200, ['opt2', 'opt1']),
      // voterA votes after endsAt -> ignored
      makeResponse(voterA, 2500, ['opt1']),
      // voterB votes for opt1
      makeResponse(voterB, 1300, ['opt1']),
    ];

    const tally = tallyPollResponses(poll, responses, voterA, 1500);
    expect(tally.totalVoters).toBe(2);
    expect(tally.counts).toEqual({ opt1: 1, opt2: 1 });
    expect(tally.myVotes).toEqual(['opt2']);
    expect(tally.ended).toBe(false);

    const endedTally = tallyPollResponses(poll, responses, voterA, 2000);
    expect(endedTally.ended).toBe(true);
  });

  it('supports multiplechoice votes per voter without double-counting duplicate tags', () => {
    const poll = parsePollEvent(
      makePoll({
        tags: [
          ['option', 'opt1', 'Apple'],
          ['option', 'opt2', 'Banana'],
          ['polltype', 'multiplechoice'],
        ],
      }),
    )!;
    const responses = [makeResponse(voterA, 1100, ['opt1', 'opt2', 'opt1', 'unknown'])];

    const tally = tallyPollResponses(poll, responses, voterA, 1500);
    expect(tally.totalVoters).toBe(1);
    expect(tally.counts).toEqual({ opt1: 1, opt2: 1 });
    expect(tally.myVotes).toEqual(['opt1', 'opt2']);
    expect(tally.ended).toBe(false);
  });

  it('builds a valid kind:1018 response template', () => {
    const tmpl = buildPollResponseTemplate(pollId, ['opt2', 'opt1', 'opt2'], 1600);
    expect(tmpl).toEqual({
      kind: POLL_RESPONSE_KIND,
      created_at: 1600,
      tags: [
        ['e', pollId],
        ['response', 'opt2'],
        ['response', 'opt1'],
      ],
      content: '',
    });
  });
});
