import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CaptureUpdateAction } from '@excalidraw/excalidraw'
import type { AppState, ExcalidrawImperativeAPI, OnUserFollowedPayload } from '@excalidraw/excalidraw/types'
import type { WhiteboardRealtimeRoom } from '@/lib/whiteboardsApi'
import type { WhiteboardRealtimeEvent } from '@/lib/whiteboards'
import { useWhiteboardPresentation } from '@/hooks/useWhiteboardPresentation'

function presentationFixture() {
  return {
    presentation_id: 'presentation-1',
    actor: { id: 'presenter-1', kind: 'user', display_name: 'Ana', access: 'edit' },
    started_at: '2026-08-17T10:00:00Z',
  }
}

function editorFixture() {
  let followListener: ((payload: OnUserFollowedPayload) => void) | null = null
  let scrollListener: (() => void) | null = null
  let appState = {
    width: 800,
    height: 600,
    scrollX: 0,
    scrollY: 0,
    zoom: { value: 1 },
    userToFollow: null,
    followedBy: new Set(),
  } as unknown as AppState
  const updateScene = vi.fn((update: { appState?: Partial<AppState> }) => {
    const previousFollow = appState.userToFollow
    appState = { ...appState, ...(update.appState || {}) } as AppState
    if (previousFollow !== appState.userToFollow) {
      if (previousFollow) followListener?.({ userToFollow: previousFollow, action: 'UNFOLLOW' })
      if (appState.userToFollow) followListener?.({ userToFollow: appState.userToFollow, action: 'FOLLOW' })
    }
  })
  const api = {
    getAppState: () => appState,
    updateScene,
    onUserFollow: (listener: (payload: OnUserFollowedPayload) => void) => {
      followListener = listener
      return () => { followListener = null }
    },
    onScrollChange: (listener: () => void) => {
      scrollListener = listener
      return () => { scrollListener = null }
    },
  } as unknown as ExcalidrawImperativeAPI
  return {
    api,
    updateScene,
    getAppState: () => appState,
    follow: (socketId: string, username = '') => updateScene({ appState: { userToFollow: { socketId, username } } as Partial<AppState> }),
    unfollow: () => updateScene({ appState: { userToFollow: null } as Partial<AppState> }),
    scroll: () => scrollListener?.(),
  }
}

function roomFixture() {
  return {
    isOpen: vi.fn(() => true),
    requestSync: vi.fn(),
    sendPatch: vi.fn(),
    sendCursor: vi.fn(),
    sendPresence: vi.fn(),
    startPresentation: vi.fn(),
    stopPresentation: vi.fn(),
    sendFollow: vi.fn(() => true),
    sendViewport: vi.fn(() => true),
    close: vi.fn(),
  } as unknown as WhiteboardRealtimeRoom
}

function presenterFixture() {
  const editor = editorFixture()
  const room = roomFixture()
  const roomRef = { current: room }
  const { result } = renderHook(() => useWhiteboardPresentation({
    editorAPI: editor.api,
    roomRef,
    canPresent: true,
    runWithTransientSceneSuppressed: update => update(),
  }))
  const { actor } = presentationFixture()
  const receive = (event: WhiteboardRealtimeEvent) => { result.current.handleRealtimeEvent(event) }
  const ready = () => receive({ event: 'room.ready', actor })
  const follow = (id: string, action: 'FOLLOW' | 'UNFOLLOW' = 'FOLLOW') => receive({
    event: 'follow.change',
    actor: { ...actor, id },
    data: { target_actor_id: actor.id, action },
  })
  const start = (id: string) => receive({
    event: 'presentation.changed',
    data: { status: 'started', presentation: { ...presentationFixture(), presentation_id: id } },
  })
  const stop = (id: string) => receive({
    event: 'presentation.changed',
    data: { status: 'stopped', presentation_id: id },
  })
  return { editor, room, result, receive, ready, follow, start, stop }
}

describe('useWhiteboardPresentation', () => {
  afterEach(cleanup)

  it('sends the stationary viewport for each immediate follower before the editor commits its state', () => {
    const { editor, room, result, ready, follow } = presenterFixture()
    const stale = { ...editor.getAppState(), scrollX: -40, scrollY: -80 }
    vi.spyOn(editor.api, 'getAppState').mockReturnValue(stale)
    act(() => {
      ready()
      follow('one')
      expect(room.sendViewport).toHaveBeenCalledWith([40, 80, 840, 680])
      follow('two')
      expect(room.sendViewport).toHaveBeenCalledTimes(2)
    })
    expect(editor.getAppState().followedBy).toEqual(new Set(['one', 'two']))
    expect(result.current.state.followerActorIDs).toEqual(['one', 'two'])
    expect(editor.updateScene).toHaveBeenLastCalledWith({
      appState: { followedBy: new Set(['one', 'two']) },
      captureUpdate: CaptureUpdateAction.NEVER,
    })
    act(() => {
      follow('two', 'UNFOLLOW')
      editor.scroll()
    })
    expect(room.sendViewport).toHaveBeenCalledTimes(3)
    expect(editor.getAppState().followedBy).toEqual(new Set(['one']))
    expect(room.sendPatch).not.toHaveBeenCalled()
  })

  it('keeps a recent follower across a late presence snapshot and clears recipients on leave or disconnect', () => {
    const { editor, room, result, receive, ready, follow } = presenterFixture()
    act(() => {
      ready()
      follow('one')
      receive({ event: 'presence.snapshot', data: [presentationFixture().actor] })
      editor.scroll()
    })
    expect(room.sendViewport).toHaveBeenCalledTimes(2)
    act(() => {
      receive({ event: 'presence.update', actor: { ...presentationFixture().actor, id: 'one' }, data: { status: 'left' } })
      editor.scroll()
    })
    expect(room.sendViewport).toHaveBeenCalledTimes(2)
    expect(editor.getAppState().followedBy.size).toBe(0)
    act(() => {
      follow('two')
      result.current.handleConnectionChange('closed')
      follow('late')
      ready()
      editor.scroll()
    })
    expect(room.sendViewport).toHaveBeenCalledTimes(3)
    expect(editor.getAppState().followedBy.size).toBe(0)
    expect(result.current.state.followerActorIDs).toEqual([])
  })

  it('expires only followers of the matching presentation and keeps an earlier avatar follow', () => {
    const { editor, room, ready, follow, start, stop, receive } = presenterFixture()
    act(() => {
      ready()
      follow('manual')
      receive({ event: 'presentation.snapshot', data: { presentation: null } })
      start('first')
      follow('invited')
      stop('first')
      start('next')
      follow('invited')
      stop('first')
    })
    expect(editor.getAppState().followedBy).toEqual(new Set(['manual', 'invited']))
    expect(room.sendViewport).toHaveBeenCalledTimes(3)
    act(() => {
      stop('next')
      editor.scroll()
    })
    expect(editor.getAppState().followedBy).toEqual(new Set(['manual']))
    expect(room.sendViewport).toHaveBeenCalledTimes(4)
    act(() => {
      follow('manual', 'UNFOLLOW')
      editor.scroll()
    })
    expect(room.sendViewport).toHaveBeenCalledTimes(4)
  })

  it('keeps a follower between the start ACK and broadcast and clears it on the stop ACK alone', async () => {
    const { editor, room, result, ready, follow, start, receive } = presenterFixture()
    const presentation = presentationFixture()
    vi.mocked(room.startPresentation).mockResolvedValue({ event: 'ack', data: { presentation } })
    vi.mocked(room.stopPresentation).mockResolvedValue({ event: 'ack' })
    act(ready)
    await act(async () => { await result.current.start() })
    act(() => {
      follow('one')
      start(presentation.presentation_id)
      receive({ event: 'presence.snapshot', data: [] })
    })
    expect(result.current.state.active).toEqual(presentation)
    expect(result.current.state.followerActorIDs).toEqual(['one'])
    await act(async () => { await result.current.stop() })
    act(() => editor.scroll())
    expect(room.stopPresentation).toHaveBeenCalledWith(presentation.presentation_id)
    expect(room.sendViewport).toHaveBeenCalledTimes(1)
    expect(editor.getAppState().followedBy.size).toBe(0)
  })

  it('connects invitation consent, native avatar follow and viewport replay without capture', () => {
    const editor = editorFixture()
    const room = roomFixture()
    const roomRef = { current: room }
    const runWithTransientSceneSuppressed = (update: () => void) => update()
    const { result } = renderHook(() => useWhiteboardPresentation({
      editorAPI: editor.api,
      roomRef,
      canPresent: true,
      runWithTransientSceneSuppressed,
    }))

    act(() => {
      result.current.handleRealtimeEvent({ event: 'room.ready', actor: { id: 'viewer-1', kind: 'user', display_name: 'Luis', access: 'edit' } })
      result.current.handleRealtimeEvent({ event: 'presentation.snapshot', data: { presentation: presentationFixture() } })
    })
    expect(result.current.showInvitation).toBe(true)

    act(() => result.current.acceptInvitation())
    expect(room.sendFollow).toHaveBeenCalledWith('presenter-1', 'FOLLOW')
    expect(editor.updateScene).toHaveBeenCalledWith(expect.objectContaining({ captureUpdate: CaptureUpdateAction.NEVER }))

    act(() => {
      result.current.handleRealtimeEvent({
        event: 'follow.change',
        actor: { id: 'viewer-2', kind: 'guest', display_name: 'Marta', access: 'view' },
        data: { target_actor_id: 'viewer-1', action: 'FOLLOW' },
      })
    })
    expect(room.sendViewport).toHaveBeenCalledTimes(1)

    act(() => {
      result.current.handleRealtimeEvent({
        event: 'viewport.update',
        actor: presentationFixture().actor,
        data: { bounds: [100, 50, 500, 350] },
      })
    })
    expect(editor.updateScene).toHaveBeenLastCalledWith(expect.objectContaining({ captureUpdate: CaptureUpdateAction.NEVER }))

    act(() => editor.scroll())
    expect(room.sendViewport).toHaveBeenCalledWith(expect.any(Array))
  })

  it('suppresses self-follow synchronously and preserves one remote unfollow', () => {
    const editor = editorFixture()
    const room = roomFixture()
    const roomRef = { current: room }
    const { result } = renderHook(() => useWhiteboardPresentation({
      editorAPI: editor.api,
      roomRef,
      canPresent: true,
      runWithTransientSceneSuppressed: update => update(),
    }))

    act(() => {
      result.current.handleRealtimeEvent({
        event: 'room.ready',
        actor: { id: 'viewer-1', kind: 'user', display_name: 'Luis', access: 'edit' },
      })
      editor.follow('viewer-1', 'Luis')
    })

    expect(result.current.getSelfActorID()).toBe('viewer-1')
    expect(room.sendFollow).not.toHaveBeenCalled()
    expect(editor.getAppState().userToFollow).toBeNull()
    expect(editor.updateScene).toHaveBeenLastCalledWith(expect.objectContaining({ captureUpdate: CaptureUpdateAction.NEVER }))

    act(() => {
      result.current.handleConnectionChange('closed')
      result.current.handleRealtimeEvent({
        event: 'room.ready',
        actor: { id: 'viewer-2', kind: 'user', display_name: 'Luis', access: 'edit' },
      })
    })
    expect(result.current.getSelfActorID()).toBe('viewer-2')

    act(() => editor.follow('presenter-1', 'Ana'))
    expect(room.sendFollow).toHaveBeenLastCalledWith('presenter-1', 'FOLLOW')
    vi.mocked(room.sendFollow).mockClear()

    act(() => editor.unfollow())
    expect(room.sendFollow).toHaveBeenCalledTimes(1)
    expect(room.sendFollow).toHaveBeenCalledWith('presenter-1', 'UNFOLLOW')
  })
})
