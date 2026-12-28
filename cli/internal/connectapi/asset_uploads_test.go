// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/stretchr/testify/require"
)

func TestAPIAssetUploadIdentifiesDirectRoute(t *testing.T) {
	upload := apiAssetUpload(&core.AssetUploadSession{
		Size: 20 << 20, Direct: &core.AssetUploadDirect{AssetID: "allocated", PartSize: 8 << 20, PartCount: 3},
	})
	require.EqualValues(t, 8<<20, upload.GetDirect().GetPartSize())
	require.EqualValues(t, 3, upload.GetDirect().GetPartCount())
	require.Zero(t, upload.GetMaxChunkSize())
	require.Empty(t, upload.GetAssetId(), "the asset does not exist before completion")
	require.Nil(t, apiAssetUpload(&core.AssetUploadSession{}).Direct)
}
