package artifact

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/spf13/cobra"

	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

type artifactListResponse struct {
	Artifacts []artifactItem `json:"artifacts"`
}

type artifactItem struct {
	FileName     string `json:"fileName"`
	RelativePath string `json:"relativePath"`
	Size         int64  `json:"size"`
}

type artifactResponse interface {
	StatusCode() int
	Status() string
	RawBody() io.ReadCloser
}

func sanitizeArtifactPath(outputDirAbs, outputDir, relativePath string) (destPath, displayPath, cleanRel string, err error) {
	normalized := strings.ReplaceAll(relativePath, "\\", "/")
	cleanRel = path.Clean(normalized)
	switch {
	case cleanRel == ".":
		return "", "", "", fmt.Errorf("unsafe artifact path %q", relativePath)
	case cleanRel == "..",
		strings.HasPrefix(cleanRel, "../"),
		strings.Contains(cleanRel, "/../"):
		return "", "", "", fmt.Errorf("unsafe artifact path %q", relativePath)
	case strings.HasPrefix(cleanRel, "/"):
		return "", "", "", fmt.Errorf("artifact path escapes output dir: %q", relativePath)
	}

	destPath = filepath.Join(outputDirAbs, filepath.FromSlash(cleanRel))
	relPath, relErr := filepath.Rel(outputDirAbs, destPath)
	if relErr != nil || strings.HasPrefix(relPath, "..") {
		return "", "", "", fmt.Errorf("artifact path escapes output dir: %q", relativePath)
	}

	displayPath = filepath.Join(outputDir, filepath.FromSlash(cleanRel))
	return destPath, displayPath, cleanRel, nil
}

func ensureArtifactResponse(rel string, resp artifactResponse) (io.ReadCloser, error) {
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		if rb := resp.RawBody(); rb != nil {
			_, _ = io.Copy(io.Discard, rb)
			_ = rb.Close()
		}
		return nil, fmt.Errorf("download %q failed: %s", rel, resp.Status())
	}
	body := resp.RawBody()
	if body == nil {
		return nil, errors.New("artifact response empty")
	}
	return body, nil
}

func NewCmdArtifact(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "artifact",
		Short: "Work with run artifacts",
	}

	cmd.AddCommand(
		newArtifactListCmd(f),
		newArtifactDownloadCmd(f),
	)

	return cmd
}

func newArtifactListCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls <jobPath> <buildNumber>",
		Short: "List artifacts for a run",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := fetchArtifacts(cmd, f, args[0], args[1])
			if err != nil {
				return err
			}

			return shared.PrintOutput(cmd, items, func() error {
				if len(items) == 0 {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No artifacts found")
					return nil
				}
				for _, item := range items {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%d bytes\n", item.RelativePath, item.FileName, item.Size)
				}
				return nil
			})
		},
	}

	return cmd
}

func newArtifactDownloadCmd(f *cmdutil.Factory) *cobra.Command {
	var pattern string
	var outputDir string
	var allowEmpty bool

	cmd := &cobra.Command{
		Use:   "download <jobPath> <buildNumber>",
		Short: "Download artifacts",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := fetchArtifacts(cmd, f, args[0], args[1])
			if err != nil {
				return err
			}

			if pattern == "" {
				pattern = "**/*"
			}

			matched := make([]artifactItem, 0, len(items))
			for _, item := range items {
				match, err := doublestar.Match(pattern, item.RelativePath)
				if err != nil {
					return err
				}
				if match {
					matched = append(matched, item)
				}
			}

			if len(matched) == 0 {
				if allowEmpty {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No artifacts matched pattern")
					return nil
				}
				return shared.NewExitError(3, "no artifacts matched pattern")
			}

			client, err := shared.JenkinsClient(cmd, f)
			if err != nil {
				return err
			}

			num, err := strconv.Atoi(args[1])
			if err != nil {
				return err
			}

			encoded := jenkins.EncodeJobPath(args[0])
			base := fmt.Sprintf("/%s/%d/artifact", encoded, num)
			outputDirAbs, err := filepath.Abs(outputDir)
			if err != nil {
				return fmt.Errorf("resolve output dir: %w", err)
			}

			for _, art := range matched {
				destPath, displayPath, cleanRel, err := sanitizeArtifactPath(outputDirAbs, outputDir, art.RelativePath)
				if err != nil {
					return err
				}

				if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
					return err
				}

				req := client.NewStreamingRequest().SetDoNotParseResponse(true)
				segs := strings.Split(cleanRel, "/")
				for i, s := range segs {
					segs[i] = url.PathEscape(s)
				}
				artifactPath := base + "/" + strings.Join(segs, "/")
				resp, err := client.DoRaw(req, http.MethodGet, artifactPath, nil)
				if err != nil {
					return err
				}

				body, err := ensureArtifactResponse(art.RelativePath, resp)
				if err != nil {
					return err
				}
				if err := saveArtifact(destPath, body); err != nil {
					return err
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Downloaded %s\n", displayPath); err != nil {
					return err
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVarP(&pattern, "pattern", "p", "**/*", "Glob to match artifacts")
	cmd.Flags().StringVarP(&outputDir, "output", "o", ".", "Output directory")
	cmd.Flags().BoolVar(&allowEmpty, "allow-empty", false, "Do not error when no artifacts match")
	return cmd
}

func fetchArtifacts(cmd *cobra.Command, f *cmdutil.Factory, jobPath, buildNumber string) ([]artifactItem, error) {
	client, err := shared.JenkinsClient(cmd, f)
	if err != nil {
		return nil, err
	}

	num, err := strconv.Atoi(buildNumber)
	if err != nil {
		return nil, err
	}

	encoded := jenkins.EncodeJobPath(jobPath)
	if encoded == "" {
		return nil, errors.New("job path is required")
	}
	path := fmt.Sprintf("/%s/%d/api/json", encoded, num)

	var resp artifactListResponse
	_, err = client.Do(client.NewRequest().SetQueryParam("tree", "artifacts[fileName,relativePath,size]"), http.MethodGet, path, &resp)
	if err != nil {
		return nil, err
	}

	return resp.Artifacts, nil
}

// ErrSymlinkDestination is returned when the artifact destination is a symlink.
var ErrSymlinkDestination = errors.New("refusing to write through a symlink")

func randomSuffix() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic(fmt.Sprintf("generate artifact temp suffix: %v", err))
	}
	return hex.EncodeToString(buf[:])
}

func saveArtifact(destPath string, body io.ReadCloser) (err error) {
	bodyClosed := false
	closeBody := func() error {
		bodyClosed = true
		if err := body.Close(); err != nil {
			return fmt.Errorf("close artifact body: %w", err)
		}
		return nil
	}
	defer func() {
		if !bodyClosed {
			if closeErr := closeBody(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}
	}()

	info, statErr := os.Lstat(destPath)
	if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("artifact destination %q: %w", destPath, ErrSymlinkDestination)
	}
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect artifact destination %q: %w", destPath, statErr)
	}
	if statErr == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("artifact destination %q is not a regular file", destPath)
	}
	if info != nil {
		if info.Mode().Perm()&0o222 == 0 {
			return artifactReplacementError(destPath, os.ErrPermission)
		}
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return artifactReplacementError(destPath, errors.New("destination has special mode bits"))
		}
	}

	tmpPath := filepath.Join(filepath.Dir(destPath), ".jk-artifact-"+randomSuffix())
	// New files use the process umask as os.Create did; keep replacement
	// temporaries private on POSIX until the transfer has finished.
	mode := os.FileMode(0o666)
	if info != nil {
		mode = 0o600
	}
	file, err := os.OpenFile(tmpPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("create artifact %q: %w", destPath, err)
	}
	closed := false
	defer func() {
		if !closed {
			if cerr := file.Close(); cerr != nil {
				err = errors.Join(err, fmt.Errorf("close file %q: %w", tmpPath, cerr))
			}
		}
		if err != nil {
			if removeErr := os.Remove(tmpPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove temporary artifact %q: %w", tmpPath, removeErr))
			}
		}
	}()

	if info != nil {
		if err := verifyArtifactReplacement(destPath, info, file); err != nil {
			return artifactReplacementError(destPath, err)
		}
	}
	if _, err = io.Copy(file, body); err != nil {
		return fmt.Errorf("write artifact %q: %w", destPath, err)
	}
	// A failed response close is still a failed download. Report it before
	// replacing the destination; the deferred cleanup removes only the temp.
	if err = closeBody(); err != nil {
		return err
	}
	if info != nil {
		if err := file.Chmod(info.Mode().Perm()); err != nil {
			return artifactReplacementError(destPath, err)
		}
		staged, err := file.Stat()
		if err != nil {
			return artifactReplacementError(destPath, err)
		}
		if staged.Mode().Perm() != info.Mode().Perm() {
			return artifactReplacementError(destPath, errors.New("replacement mode does not match destination"))
		}
		if err := verifyArtifactReplacement(destPath, info, file); err != nil {
			return artifactReplacementError(destPath, err)
		}
	} else if _, err := os.Lstat(destPath); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = errors.New("destination appeared during download")
		}
		return artifactReplacementError(destPath, err)
	}
	closeErr := file.Close()
	closed = true
	if closeErr != nil {
		return fmt.Errorf("close file %q: %w", tmpPath, closeErr)
	}
	if err = os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("replace artifact %q: %w", destPath, err)
	}

	return nil
}

func artifactReplacementError(destPath string, err error) error {
	return fmt.Errorf("cannot safely replace artifact %q: %w; use --output with a new directory", destPath, err)
}

func verifyArtifactReplacement(path string, expected os.FileInfo, staged *os.File) (err error) {
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(expected, current) || current.Mode() != expected.Mode() {
		return errors.New("destination changed during download")
	}
	// A rename alone only checks access to the containing directory. Require
	// the same file write access as the former in-place download, without
	// truncating or otherwise changing the destination.
	original, err := openArtifactForWrite(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, original.Close()) }()
	opened, err := original.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(expected, opened) || opened.Mode() != expected.Mode() {
		return errors.New("destination changed during download")
	}
	return verifyArtifactAccess(original, staged)
}
