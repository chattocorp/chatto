// SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
// SPDX-License-Identifier: Apache-2.0

import CoreGraphics
import CoreMedia
import CoreVideo
import Foundation
import LiveKit
@preconcurrency import ScreenCaptureKit

/// Captures a complete display, with its system audio, and feeds LiveKit.
///
/// ScreenCaptureKit has no audio-only exclusion. To keep Chatto's remote call
/// playback out of the shared audio, the filter excludes every Chatto Desktop
/// process, which also removes Chatto's windows from the shared video. The
/// LiveKit SDK's display capturer excludes only the capturing process, so the
/// helper runs its own stream and passes frames to a `BufferCapturer`.
final class DisplayCapture: NSObject, SCStreamOutput, SCStreamDelegate, @unchecked Sendable {
  /// Resend the last frame at least this often, so that a static screen keeps
  /// a 1 fps stream for new subscribers and the encoder's rate control.
  private static let resendIntervalNs: Int64 = 1_000_000_000

  private let capturer: BufferCapturer
  private let filter: SCContentFilter
  private let configuration: SCStreamConfiguration
  private var stream: SCStream?
  /// All mutable state below is confined to this queue.
  private let queue = DispatchQueue(label: "run.chatto.desktop.display-capture")
  private var lastPixelBuffer: CVPixelBuffer?
  private var lastFrameNs: Int64 = 0
  private var resendTimer: DispatchSourceTimer?
  private let onStop: @Sendable (any Error) -> Void

  /// - Parameter onStop: Called when ScreenCaptureKit ends the stream, for
  ///   example after the display disconnects or permission is revoked.
  init(
    display: SCDisplay,
    content: SCShareableContent,
    capturer: BufferCapturer,
    frameRate: Int,
    maximumWidth: Int,
    maximumHeight: Int,
    onStop: @escaping @Sendable (any Error) -> Void
  ) {
    self.capturer = capturer
    self.onStop = onStop
    filter = SCContentFilter(
      display: display,
      excludingApplications: content.applications.filter {
        isChattoDesktopApplication($0.bundleIdentifier)
      },
      exceptingWindows: []
    )
    let size = Self.captureSize(
      displayID: display.displayID,
      maximumWidth: maximumWidth,
      maximumHeight: maximumHeight
    )
    configuration = SCStreamConfiguration()
    configuration.width = size.width
    configuration.height = size.height
    configuration.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(frameRate))
    configuration.queueDepth = 5
    configuration.pixelFormat = kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
    configuration.showsCursor = true
    configuration.capturesAudio = true
    configuration.excludesCurrentProcessAudio = true
    configuration.sampleRate = 48_000
    configuration.channelCount = 2
    super.init()
  }

  /// Start capture. The first frame resolves the track dimensions, which
  /// LiveKit needs before the video track can be published.
  func start() async throws {
    let stream = SCStream(filter: filter, configuration: configuration, delegate: self)
    self.stream = stream
    try stream.addStreamOutput(self, type: .screen, sampleHandlerQueue: queue)
    try stream.addStreamOutput(self, type: .audio, sampleHandlerQueue: queue)
    try await stream.startCapture()
    queue.sync {
      let timer = DispatchSource.makeTimerSource(queue: queue)
      timer.schedule(deadline: .now() + 1, repeating: 1)
      timer.setEventHandler { [weak self] in self?.resendStaleFrame() }
      timer.resume()
      resendTimer = timer
    }
  }

  func stop() async {
    queue.sync {
      resendTimer?.cancel()
      resendTimer = nil
    }
    // A stream that ScreenCaptureKit already stopped reports an error here.
    try? await stream?.stopCapture()
  }

  /// Fit the display's pixel size into the maximum size without upscaling.
  /// The result is even in both dimensions, as encoders require.
  static func captureSize(
    pixelWidth: Int,
    pixelHeight: Int,
    maximumWidth: Int,
    maximumHeight: Int
  ) -> (width: Int, height: Int) {
    guard pixelWidth > 0, pixelHeight > 0 else { return (maximumWidth, maximumHeight) }
    let scale = min(
      1,
      Double(maximumWidth) / Double(pixelWidth),
      Double(maximumHeight) / Double(pixelHeight)
    )
    let even = { (value: Double) in max(2, Int(value) & ~1) }
    return (even(Double(pixelWidth) * scale), even(Double(pixelHeight) * scale))
  }

  private static func captureSize(
    displayID: CGDirectDisplayID,
    maximumWidth: Int,
    maximumHeight: Int
  ) -> (width: Int, height: Int) {
    let mode = CGDisplayCopyDisplayMode(displayID)
    return captureSize(
      pixelWidth: mode?.pixelWidth ?? CGDisplayPixelsWide(displayID),
      pixelHeight: mode?.pixelHeight ?? CGDisplayPixelsHigh(displayID),
      maximumWidth: maximumWidth,
      maximumHeight: maximumHeight
    )
  }

  func stream(
    _ stream: SCStream,
    didOutputSampleBuffer sampleBuffer: CMSampleBuffer,
    of outputType: SCStreamOutputType
  ) {
    guard sampleBuffer.isValid else { return }
    switch outputType {
    case .screen:
      // ScreenCaptureKit also sends idle and blank frames without new pixels.
      guard
        let attachments = CMSampleBufferGetSampleAttachmentsArray(
          sampleBuffer,
          createIfNecessary: false
        ) as? [[SCStreamFrameInfo: Any]],
        let rawStatus = attachments.first?[.status] as? Int,
        SCFrameStatus(rawValue: rawStatus) == .complete,
        let pixelBuffer = sampleBuffer.imageBuffer
      else { return }
      send(pixelBuffer)
    case .audio:
      guard let buffer = sampleBuffer.toAVAudioPCMBuffer() else { return }
      AudioManager.shared.mixer.capture(appAudio: buffer)
    default:
      return
    }
  }

  func stream(_ stream: SCStream, didStopWithError error: any Error) {
    onStop(error)
  }

  private func send(_ pixelBuffer: CVPixelBuffer) {
    let now = VideoCapturer.createTimeStampNs()
    lastPixelBuffer = pixelBuffer
    lastFrameNs = now
    capturer.capture(pixelBuffer, timeStampNs: now)
  }

  private func resendStaleFrame() {
    guard
      let pixelBuffer = lastPixelBuffer,
      VideoCapturer.createTimeStampNs() - lastFrameNs >= Self.resendIntervalNs
    else { return }
    send(pixelBuffer)
  }
}
