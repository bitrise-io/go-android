package androidartifact

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/bitrise-io/go-utils/v2/mocks"
	"github.com/stretchr/testify/mock"
)

const (
	sampleArtifactsRepoURL = "https://github.com/bitrise-io/sample-artifacts.git"
	// Pinned so that changes in sample-artifacts can't break these tests.
	sampleArtifactsCommit = "fb5bf3b40dcb9de243e1fbd2780f7f1765cbbafe"
)

// checkoutSampleArtifacts fetches only the given files of the public
// sample-artifacts repo: a depth 1 fetch of the pinned commit without blobs,
// then a sparse checkout that downloads just the blobs of these files.
// The full repo is ~300 MB, so a plain clone would be much slower.
// It returns the directory of the checkout.
func checkoutSampleArtifacts(t *testing.T, paths ...string) string {
	t.Helper()

	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %s\n%s", args, err, out)
		}
	}

	git("init", "--quiet")
	git("remote", "add", "origin", sampleArtifactsRepoURL)
	git(append([]string{"sparse-checkout", "set", "--no-cone"}, paths...)...)
	git("fetch", "--quiet", "--depth", "1", "--filter", "blob:none", "origin", sampleArtifactsCommit)
	git("checkout", "--quiet", "FETCH_HEAD")

	return dir
}

const testArtifactAndroidManifest string = `<manifest xmlns:android="http://schemas.android.com/apk/res/android" android:versionCode="1" android:versionName="1.0" package="com.example.birmachera.myapplication">
	<uses-sdk android:minSdkVersion="17" android:targetSdkVersion="28"></uses-sdk>
	<uses-permission android:name="android.permission.INTERNET"></uses-permission>
	<application android:theme="null" android:label="My Application" android:icon="res/mipmap-xxxhdpi-v4/ic_launcher.png" android:debuggable="true" android:allowBackup="true" android:supportsRtl="true" android:roundIcon="res/mipmap-xxxhdpi-v4/ic_launcher_round.png" android:appComponentFactory="android.support.v4.app.CoreComponentFactory">
		<activity android:name="com.example.birmachera.myapplication.MainActivity">
			<intent-filter>
				<action android:name="android.intent.action.MAIN"></action>
				<category android:name="android.intent.category.LAUNCHER"></category>
			</intent-filter>
		</activity>
	</application>
</manifest>`

// fakeAaptDumpBadgingOutput is what `aapt dump badging` would print for the
// "apk with unicode app name" fixture; used to exercise the aapt fallback path
// without needing an installed Android SDK.
const fakeAaptDumpBadgingOutput = `package: name='com.example.myapplicationUnicode' versionCode='1' versionName='1.0'
sdkVersion:'33'
application-label:'My Application Unicode 🤪'
application: label='My Application Unicode 🤪' icon='res/mipmap-mdpi-v4/ic_launcher.png'`

// fakeSDKLocator satisfies SDKLocator without requiring an installed Android SDK.
type fakeSDKLocator struct {
	path string
	err  error
}

func (f fakeSDKLocator) LatestBuildToolPath(_ string) (string, error) {
	return f.path, f.err
}

func TestGetAPKInfoWithFallback(t *testing.T) {
	tLogger := &testLogger{}

	aaptCmd := mocks.NewCommand(t)
	aaptCmd.On("RunAndReturnTrimmedCombinedOutput").Return(fakeAaptDumpBadgingOutput, nil)

	cmdFactory := mocks.NewFactory(t)
	cmdFactory.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(aaptCmd)

	sdkModel := fakeSDKLocator{path: "aapt"}

	tests := []struct {
		name    string
		apkPath string
		want    Info
		wantErr bool
	}{
		{
			name:    "valid apk",
			apkPath: "apks/app-debug.apk",
			want: Info{
				AppName:           "My Application",
				PackageName:       "com.example.birmachera.myapplication",
				VersionCode:       "1",
				VersionName:       "1.0",
				MinSDKVersion:     "17",
				RawPackageContent: testArtifactAndroidManifest,
			},
		},
		{
			name:    "apk with unicode app name",
			apkPath: "apks/app-debug-uncode-name.apk",
			want: Info{
				AppName:       "My Application Unicode 🤪",
				PackageName:   "com.example.myapplicationUnicode",
				VersionCode:   "1",
				VersionName:   "1.0",
				MinSDKVersion: "33",
			},
		},
	}

	var apkPaths []string
	for _, tt := range tests {
		apkPaths = append(apkPaths, tt.apkPath)
	}
	artifactsDir := checkoutSampleArtifacts(t, apkPaths...)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apkPath := filepath.Join(artifactsDir, tt.apkPath)

			got, err := GetAPKInfoWithFallback(tLogger, cmdFactory, sdkModel, apkPath)
			if (err != nil) != tt.wantErr {
				t.Errorf("GetAPKInfoWithFallback() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if got.AppName != tt.want.AppName {
				t.Fatalf("GetAPKInfo() app name = %+v, want %+v", got.AppName, tt.want.AppName)
			}
			if got.PackageName != tt.want.PackageName {
				t.Fatalf("GetAPKInfo() package name = %+v, want %+v", got.PackageName, tt.want.PackageName)
			}
			if got.VersionCode != tt.want.VersionCode {
				t.Fatalf("GetAPKInfo() version code = %+v, want %+v", got.VersionCode, tt.want.VersionCode)
			}
			if got.VersionName != tt.want.VersionName {
				t.Fatalf("GetAPKInfo() version name = %+v, want %+v", got.VersionName, tt.want.VersionName)
			}
			if got.MinSDKVersion != tt.want.MinSDKVersion {
				t.Fatalf("GetAPKInfo() min sdk version = %+v, want %+v", got.MinSDKVersion, tt.want.MinSDKVersion)
			}
			if tt.want.RawPackageContent != "" && got.RawPackageContent != tt.want.RawPackageContent {
				t.Fatalf("GetAPKInfo() raw package content = %+v, want %+v", got.RawPackageContent, tt.want.RawPackageContent)
			}
		})
	}
}
