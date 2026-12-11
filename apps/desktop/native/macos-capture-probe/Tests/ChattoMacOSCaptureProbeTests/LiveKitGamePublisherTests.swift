// SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
// SPDX-License-Identifier: Apache-2.0

import Foundation
import LiveKit
import Testing

@testable import ChattoMacOSCaptureProbe

@Test
func gameVideoOptionsPublishThreeGamingLayers() throws {
  let options = LiveKitGamePublisher.makeVideoPublishOptions(frameRate: 60, codec: .h265)

  #expect(options.simulcast)
  #expect(options.preferredCodec == .h265)
  #expect(options.preferredBackupCodec == nil)
  #expect(options.degradationPreference == .maintainFramerate)
  #expect(options.streamName == "game-capture")

  let full = try #require(options.screenShareEncoding)
  #expect(full.maxBitrate == 8_000_000)
  #expect(full.maxFps == 60)

  #expect(options.screenShareSimulcastLayers.count == 2)
  let low = options.screenShareSimulcastLayers[0]
  #expect(low.dimensions.width == 640)
  #expect(low.dimensions.height == 360)
  #expect(low.encoding.maxBitrate == 1_000_000)
  #expect(low.encoding.maxFps == 30)

  let middle = options.screenShareSimulcastLayers[1]
  #expect(middle.dimensions.width == 1280)
  #expect(middle.dimensions.height == 720)
  #expect(middle.encoding.maxBitrate == 4_000_000)
  #expect(middle.encoding.maxFps == 60)
}

@Test
func lowerLayersDoNotExceedRequestedFrameRate() {
  let options = LiveKitGamePublisher.makeVideoPublishOptions(frameRate: 24)

  #expect(options.screenShareEncoding?.maxFps == 24)
  #expect(options.screenShareSimulcastLayers[0].encoding.maxFps == 24)
  #expect(options.screenShareSimulcastLayers[1].encoding.maxFps == 24)
}

@Test
func omittedCodecDefaultsToH264WithoutABackupCodec() {
  let options = LiveKitGamePublisher.makeVideoPublishOptions(frameRate: 60)
  #expect(options.preferredCodec == .h264)
  #expect(options.preferredBackupCodec == nil)
  #expect(options.screenShareEncoding?.maxBitrate == 8_000_000)
}

@Test
func singleLayerH264TestPreservesTheFullResolutionBudget() throws {
  let options = LiveKitGamePublisher.makeVideoPublishOptions(frameRate: 60, codec: .h264, simulcast: false)
  let regular = LiveKitGamePublisher.makeVideoPublishOptions(frameRate: 60, codec: .h264)
  #expect(!options.simulcast)
  #expect(options.screenShareSimulcastLayers.isEmpty)
  #expect(options.preferredCodec == .h264)
  #expect(options.preferredBackupCodec == nil)
  #expect(options.screenShareEncoding == regular.screenShareEncoding)
  #expect(options.degradationPreference == .maintainResolution)
  #expect(regular.degradationPreference == .maintainFramerate)
  #expect(options.streamName == regular.streamName)

  let diagnostic = PublisherDiagnostic(phase: "sample", requestedCodec: "h264", simulcast: false, maintainsResolution: true, availableOutgoingBps: 6_000_000)
  let json = try #require(JSONSerialization.jsonObject(with: JSONEncoder().encode(diagnostic)) as? [String: Any])
  #expect(json["simulcast"] as? Bool == false)
  #expect(json["maintainsResolution"] as? Bool == true)
  #expect(json["availableOutgoingBps"] as? Double == 6_000_000)
}

@Test
func developmentAndReleaseWindowsAreExcludedFromCapture() {
  #expect(isChattoDesktopApplication("run.chatto.desktop"))
  #expect(isChattoDesktopApplication("run.chatto.desktop.dev"))
  #expect(!isChattoDesktopApplication("com.example.game"))
  #expect(!LiveKitGamePublisher.capturesAudio(for: .window(42), windowBundleIdentifier: "run.chatto.desktop.dev"))
}

@Test
func diagnosticRatesUseCounterDeltasAndHandleResetOrInactiveStreams() throws {
  let start = VideoCounterSample(timestamp: 1_000_000, bytes: 100, frames: 10, qp: 200, encodeSeconds: 0.2)
  let next = VideoCounterSample(timestamp: 2_000_000, bytes: 1_000_100, frames: 70, qp: 1400, encodeSeconds: 0.5)
  let rates = next.rates(since: start)
  #expect(rates.bps == 8_000_000)
  #expect(rates.qp == 20)
  #expect(abs(try #require(rates.encodeMs) - 5) < 0.0001)
  #expect(start.rates(since: next).bps == nil)
  #expect(start.rates(since: start).bps == nil)
  #expect(next.rates(since: nil).bps == nil)
  let idle = VideoCounterSample(timestamp: 3_000_000, bytes: next.bytes, frames: next.frames, qp: next.qp, encodeSeconds: next.encodeSeconds)
  #expect(idle.rates(since: next).bps == 0)
  #expect(idle.rates(since: next).qp == nil)
  let reset = VideoCounterSample(timestamp: 4_000_000, bytes: 0, frames: 0, qp: 0, encodeSeconds: 0)
  #expect(reset.rates(since: idle).bps == nil)
  #expect(PublisherDiagnostics.encoderCategory("VideoToolbox" ) == "VideoToolbox")
  #expect(PublisherDiagnostics.encoderCategory("arbitrary private text") == "unknown")
  #expect(PublisherDiagnostics.codecProfile("level-asymmetry-allowed=1;profile-level-id=640c34") == "640c34")
  #expect(PublisherDiagnostics.codecProfile("profile-id=private text") == nil)
}

@Test
func nativePublisherRoomEnablesDynacast() {
  let videoOptions = LiveKitGamePublisher.makeVideoPublishOptions(frameRate: 60)
  let audioOptions = AudioPublishOptions()
  let roomOptions = LiveKitGamePublisher.makeRoomOptions(
    videoOptions: videoOptions,
    audioOptions: audioOptions,
    e2eeKey: "test-key"
  )

  #expect(roomOptions.dynacast)
  #expect(roomOptions.defaultVideoPublishOptions == videoOptions)
  #expect(roomOptions.defaultAudioPublishOptions == audioOptions)
}

@Test
func intervalDiagnosticsAlignRatesAndPreserveMissingCounters() throws {
  let start = VideoCounterSample(
    timestamp: 1_000_000, bytes: 100, frames: 10, qp: nil, encodeSeconds: nil,
    targetBytes: 200, sentFrames: 8, sentPackets: 100, packetSendSeconds: 1
  )
  let end = VideoCounterSample(
    timestamp: 3_000_000, bytes: 1_000_100, frames: 110, qp: 3900, encodeSeconds: 1,
    targetBytes: 2_000_200, sentFrames: 98, sentPackets: 300, packetSendSeconds: 1.4
  )
  let rates = end.rates(since: start)
  #expect(rates.intervalMs == 2000)
  #expect(rates.bps == 4_000_000)
  #expect(rates.encodedTargetBps == 8_000_000)
  #expect(rates.encodedFps == 50)
  #expect(rates.sentFps == 45)
  #expect(abs(try #require(rates.packetSendDelayMs) - 2) < 0.0001)
  #expect(rates.qp == nil)
  #expect(rates.encodeMs == nil)

  let reset = VideoCounterSample(
    timestamp: 4_000_000, bytes: 0, frames: 120, qp: 4290, encodeSeconds: 1.1,
    targetBytes: nil, sentFrames: 0, sentPackets: 300, packetSendSeconds: 1.4
  ).rates(since: end)
  #expect(reset.bps == nil)
  #expect(reset.encodedTargetBps == nil)
  #expect(reset.sentFps == nil)
  #expect(reset.packetSendDelayMs == nil)
  #expect(reset.encodedFps == 10)
  #expect(reset.qp == 39)

  let invalid = VideoCounterSample(timestamp: .infinity, bytes: 1, frames: 1, qp: 1, encodeSeconds: 1)
  #expect(invalid.rates(since: start).intervalMs == nil)
}

@Test
func nativeSourceMediaPolicyAvoidsDisplayAudioFeedback() {
  #expect(
    LiveKitGamePublisher.capturesAudio(
      for: .window(42),
      windowBundleIdentifier: "com.example.game"
    )
  )
  #expect(
    !LiveKitGamePublisher.capturesAudio(
      for: .window(42),
      windowBundleIdentifier: chattoDesktopApplicationBundleIdentifier
    )
  )
  #expect(!LiveKitGamePublisher.showsCursor(for: .window(42)))
  #expect(LiveKitGamePublisher.capturesAudio(for: .display(7)))
  #expect(LiveKitGamePublisher.showsCursor(for: .display(7)))
}

@Test
func chattoHelpersAreExcludedFromDisplayCapture() {
  // Electron plays call audio from a helper process, not from the main app.
  #expect(isChattoDesktopApplication("run.chatto.desktop.helper"))
  #expect(isChattoDesktopApplication("run.chatto.desktop.dev.helper.Renderer"))
  #expect(isChattoDesktopApplication("run.chatto.desktop.capture-helper"))
  #expect(!isChattoDesktopApplication("run.chatto.desktopish"))
  #expect(!isChattoDesktopApplication(nil))
}

@Test
func displayCaptureSizeFitsWithoutUpscaling() {
  let retina = DisplayCapture.captureSize(pixelWidth: 3024, pixelHeight: 1964, maximumWidth: 1920, maximumHeight: 1080)
  #expect(retina.width == 1662 && retina.height == 1080)
  let small = DisplayCapture.captureSize(pixelWidth: 1280, pixelHeight: 801, maximumWidth: 1920, maximumHeight: 1080)
  #expect(small.width == 1280 && small.height == 800)
  let wide = DisplayCapture.captureSize(pixelWidth: 5120, pixelHeight: 1440, maximumWidth: 1920, maximumHeight: 1080)
  #expect(wide.width == 1920 && wide.height == 540)
}

@Test
func sourcePreviewFramesKeepBinaryPreviewsOutOfJSON() throws {
  let first = Data([0xff, 0xd8, 0xff, 0x01])
  let second = Data([0xff, 0xd8, 0xff, 0x02, 0x03])
  let manifest = SourcePreviewManifest(sources: [
    SourcePreviewRecord(
      kind: .display,
      nativeID: 7,
      applicationName: nil,
      bundleIdentifier: nil,
      title: "",
      width: 2560,
      height: 1440,
      displayIndex: 1,
      isMainDisplay: true,
      previewByteLength: first.count
    ),
    SourcePreviewRecord(
      kind: .window,
      nativeID: 42,
      applicationName: "Moonring",
      bundleIdentifier: "com.example.moonring",
      title: "Moonring",
      width: 1920,
      height: 1080,
      displayIndex: nil,
      isMainDisplay: nil,
      previewByteLength: second.count
    ),
  ])

  let frame = try SourcePreviewProtocol.encode(manifest: manifest, previews: [first, second])
  let manifestLength = frame.prefix(4).reduce(UInt32(0)) { ($0 << 8) | UInt32($1) }
  let manifestStart = 4
  let manifestEnd = manifestStart + Int(manifestLength)
  let decoded = try JSONDecoder().decode(
    SourcePreviewManifest.self,
    from: frame[manifestStart..<manifestEnd]
  )

  #expect(decoded == manifest)
  #expect(frame[manifestEnd..<(manifestEnd + first.count)] == first)
  #expect(frame[(manifestEnd + first.count)...] == second)
}
