//go:build mage
// +build mage

package main

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/hmerritt/reactenv/version"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/fatih/color"
	"github.com/magefile/mage/sh"
)

const (
	APP_NAME        = version.AppName
	BINARY_FILENAME = version.BinaryFilename
	MODULE_NAME     = "hmerritt/reactenv" // go.mod module name
	LOG_LEVEL       = 4                   // 5 = debug, 4 = info, 3 = warn, 2 = error
)

// ----------------------------------------------------------------------------
// region Runtime
// ----------------------------------------------------------------------------

// Runs a single cmd command, and streams the output to stdout
func RunStream(args []string, dir string, addPadding bool) error {
	cmd := exec.Command(args[0], args[1:]...)

	if dir != "" {
		cmd.Dir = dir
	}

	if addPadding {
		fmt.Println("")
	}

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	err := cmd.Start()

	if err != nil {
		return err
	}

	pipeHandler := func(pipe io.ReadCloser, textColor color.Attribute) {
		scanner := bufio.NewScanner(pipe)
		scanner.Split(bufio.ScanLines)
		for scanner.Scan() {
			color.Set(textColor)
			fmt.Println(scanner.Text())
			color.Unset()
		}
	}

	go func() {
		pipeHandler(stdout, color.Reset)
	}()

	go func() {
		pipeHandler(stderr, color.Reset)
	}()

	cmd.Wait()

	if addPadding {
		fmt.Println("")
	}

	exitCode := cmd.ProcessState.ExitCode()

	if exitCode != 0 {
		return fmt.Errorf("command exited with code %d", exitCode)
	}

	return nil
}

// Runs multiple cmd commands one-by-one
func RunSync(commands [][]string) error {
	for _, cmd := range commands {
		if len(cmd) == 0 {
			continue
		}

		if err := sh.Run(cmd[0], cmd[1:]...); err != nil {
			return err
		}
	}

	return nil
}

// Runs multiple commands in parallel
func RunParallel(commands [][]string) error {
	var wg sync.WaitGroup
	var errCatch error = nil

	// Launch a goroutine for each command.
	for _, cmd := range commands {
		if len(cmd) == 0 {
			continue
		}

		wg.Add(1)

		go func(cmd []string) {
			defer wg.Done()
			if err := sh.Run(cmd[0], cmd[1:]...); err != nil {
				errCatch = err
			}
		}(cmd)
	}

	// Wait for all the goroutines to finish.
	wg.Wait()

	// If any of the commands failed, return the first error.
	if errCatch != nil {
		return errCatch
	}

	return nil
}

// ----------------------------------------------------------------------------
// region CLI
// ----------------------------------------------------------------------------

type Logger struct {
	// The logging level the logger should log at. This is typically (and defaults
	// to) `Info`, which allows Info(), Warn(), Error() and Fatal() to be logged.
	Level uint32

	// Name of the function Logger was initiated from.
	FnInitName string

	// Timestamp of Logger initiation.
	InitTimestamp time.Time

	// Timestamp of the most recent log. Used to calculate and show the time in
	// milliseconds since last log.
	PrevTimestamp time.Time
}

func NewLogger() *Logger {
	// Function name
	pc, _, _, _ := runtime.Caller(1)
	funcName := runtime.FuncForPC(pc).Name()
	funcName = funcName[strings.LastIndex(funcName, ".")+1:] // Removes package name

	return &Logger{
		Level:         LOG_LEVEL,
		FnInitName:    funcName,
		InitTimestamp: time.Now(),
		PrevTimestamp: time.Now(),
	}
}

func (l *Logger) log(level uint32, a ...interface{}) {
	if l.Level < level {
		return
	}

	currentTime := time.Now()
	formattedTime := currentTime.Format("2006-01-02 15:04:05")
	toLog := fmt.Sprintf("%s (%s) +%9s => ", formattedTime, l.FnInitName, DurationSince(l.PrevTimestamp))

	messages := make([]interface{}, 0)
	messages = append(messages, toLog)
	messages = append(messages, a...)
	fmt.Println(messages...)
	l.PrevTimestamp = currentTime
}

func (l *Logger) SetLevel(level uint32) {
	l.Level = level
}
func (l *Logger) Error(messages ...interface{}) error {
	color.Set(color.FgRed)
	defer color.Unset()
	l.log(2, messages...)
	return errors.New(strings.Trim(strings.Join(strings.Fields(fmt.Sprint(messages)), " "), "[]"))
}
func (l *Logger) Warn(messages ...interface{}) {
	color.Set(color.FgYellow)
	defer color.Unset()
	l.log(3, messages...)
}
func (l *Logger) Info(messages ...interface{}) {
	l.log(4, messages...)
}
func (l *Logger) Debug(messages ...interface{}) {
	l.log(5, messages...)
}
func (l *Logger) End() {
	color.Set(color.FgCyan)
	defer color.Unset()
	l.log(4, fmt.Sprintf("took %s", DurationSince(l.InitTimestamp)))
}

func DurationSince(since time.Time) string {
	ms := time.Since(since).Milliseconds()

	if ms < 1000 {
		return fmt.Sprintf("%.2fms", float64(ms))
	}

	if ms < 60000 {
		s := float64(ms) / 1000
		return fmt.Sprintf("%.2fs", s)
	}

	m := float64(ms) / 60000
	return fmt.Sprintf("%.2fm", m)
}

// ----------------------------------------------------------------------------
// region FLAGS + GIT
// ----------------------------------------------------------------------------

func BuildLdFlagValue(packageName, name, value string) string {
	return fmt.Sprintf("-X %s/%s.%s=%s", MODULE_NAME, packageName, name, value)
}

func LdFlagString() string {
	return fmt.Sprintf(
		"-s -w %s %s %s",
		BuildLdFlagValue("version", "GitCommit", GitHash()),
		BuildLdFlagValue("version", "GitBranch", GitBranch()),
		BuildLdFlagValue("version", "BuildDate", time.Now().Format("2006-01-02+15:04:05")),
	)
}

// Returns the short hash of the current Git commit.
func GitHash() string {
	gitHash, _ := sh.Output("git", "rev-parse", "--short", "HEAD")
	return gitHash
}

// Returns the current Git branch name.
//
// Patches inconsistencies with common CI environments.
func GitBranch() string {
	gitBranch, _ := sh.Output("git", "rev-parse", "--abbrev-ref", "HEAD")

	// Detect CircleCI
	if len(os.Getenv("CIRCLE_BRANCH")) > 0 {
		gitBranch = os.Getenv("CIRCLE_BRANCH")
	}

	// Detect GitHub Actions CI
	if len(os.Getenv("GITHUB_REF_NAME")) > 0 && os.Getenv("GITHUB_REF_TYPE") == "branch" {
		gitBranch = os.Getenv("GITHUB_REF_NAME")
	}

	// Detect GitLab CI
	if len(os.Getenv("CI_COMMIT_BRANCH")) > 0 {
		gitBranch = os.Getenv("CI_COMMIT_BRANCH")
	}

	// Detect Netlify CI + generic
	if len(os.Getenv("BRANCH")) > 0 {
		gitBranch = os.Getenv("BRANCH")
	}

	// Detect HEAD state, and remove it.
	if gitBranch == "HEAD" {
		gitBranch = ""
	}

	return gitBranch
}

// ----------------------------------------------------------------------------
// region FILES
// ----------------------------------------------------------------------------

// Returns the filename of the application binary, based on the current OS.
func BinaryFilenameForCurrentOS(filename string) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("%s.exe", filename)
	}
	return filename
}

func FileCopy(src, dst string) error {
	input, err := os.ReadFile(src)
	if err != nil {
		return err
	}

	err = os.WriteFile(dst, input, 0644)
	if err != nil {
		return err
	}

	return nil
}

func FileMove(src, dst string) error {
	return os.Rename(src, dst)
}

// Adds a single file to a zip writer
func ZipAddFile(zipWriter *zip.Writer, filePath string) error {
	fileToZip, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer fileToZip.Close()

	info, err := fileToZip.Stat()
	if err != nil {
		return err
	}

	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}

	header.Method = zip.Deflate

	writer, err := zipWriter.CreateHeader(header)
	if err != nil {
		return err
	}

	_, err = io.Copy(writer, fileToZip)
	if err != nil {
		return err
	}

	return nil
}

// Zip one or more files
func ZipFiles(zipPath string, files ...string) error {
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer zipFile.Close()

	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()

	// Add the files to the ZIP archive
	for _, file := range files {
		err = ZipAddFile(zipWriter, file)
		if err != nil {
			return err
		}
	}

	return nil
}

// Zip an entire directory. Preserves directory structure.
func ZipDir(zipPath, dirPath string) error {
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer zipFile.Close()

	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()

	return filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(dirPath, path)
		if err != nil {
			return err
		}

		header.Name = filepath.ToSlash(relPath)
		header.Method = zip.Deflate

		writerPart, err := zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}

		if !info.IsDir() {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()

			_, err = io.Copy(writerPart, file)
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// ----------------------------------------------------------------------------
// region FTP
// ----------------------------------------------------------------------------

type FTP struct {
	Config *ssh.ClientConfig
	Conn   *ssh.Client
	Client *sftp.Client
}

func NewFTP(host, username, password string) (*FTP, error) {
	config := &ssh.ClientConfig{
		User: username,
		Auth: []ssh.AuthMethod{
			ssh.Password(password),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}

	conn, err := ssh.Dial("tcp", fmt.Sprintf("%s:%s", host, "22"), config)
	if err != nil {
		return nil, err
	}

	client, err := sftp.NewClient(conn)
	if err != nil {
		return nil, err
	}

	return &FTP{
		Config: config,
		Conn:   conn,
		Client: client,
	}, nil
}

func (f *FTP) Close() error {
	err := f.Conn.Close()
	if err != nil {
		return err
	}
	return f.Client.Close()
}

func (f *FTP) UploadFile(localFilePath, remotePath string) error {
	localFile, err := os.Open(localFilePath)
	if err != nil {
		return err
	}
	defer localFile.Close()

	remoteFile, err := f.Client.Create(remotePath)
	if err != nil {
		return err
	}
	defer remoteFile.Close()

	_, err = remoteFile.ReadFrom(localFile)
	if err != nil {
		return err
	}

	return nil
}

func (f *FTP) UploadDir(localPath, remotePath string) error {
	err := f.Client.Mkdir(remotePath)
	if err != nil && !os.IsExist(err) {
		// If the directory already exists, ignore the error
		return err
	}

	localDir, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer localDir.Close()

	return filepath.Walk(localPath, func(fpath string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(localPath, fpath)
		if err != nil {
			return err
		}

		if info.IsDir() {
			err = f.Client.Mkdir(path.Join(remotePath, relPath))
			if err != nil && !os.IsExist(err) {
				// If the directory already exists, ignore the error
				return err
			}
		} else {
			err = f.UploadFile(fpath, path.Join(remotePath, relPath))
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// Upload all files in a directory to a FTP server
func FTPUploadDir(host, username, password, remotePath, localPath, releaseVersion string) error {
	log := NewLogger()
	defer log.End()

	if host == "" || username == "" || password == "" || remotePath == "" || localPath == "" || releaseVersion == "" {
		return errors.New("required FTP environment variables not set")
	}

	config := &ssh.ClientConfig{
		User: username,
		Auth: []ssh.AuthMethod{
			ssh.Password(password),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}

	conn, err := ssh.Dial("tcp", fmt.Sprintf("%s:%s", host, "22"), config)
	if err != nil {
		return err
	}
	defer conn.Close()

	client, err := sftp.NewClient(conn)
	if err != nil {
		return err
	}
	defer client.Close()

	err = client.Mkdir(remotePath)
	if err != nil && !os.IsExist(err) {
		// If the directory already exists, ignore the error
		return err
	}

	localDir, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer localDir.Close()

	files, err := localDir.Readdir(-1)
	if err != nil {
		return err
	}

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		localFilePath := path.Join(localPath, file.Name())
		remoteFilePath := path.Join(remotePath, file.Name())

		localFile, err := os.Open(localFilePath)
		if err != nil {
			return err
		}
		defer localFile.Close()

		remoteFile, err := client.Create(remoteFilePath)
		if err != nil {
			return err
		}
		defer remoteFile.Close()

		_, err = remoteFile.ReadFrom(localFile)
		if err != nil {
			return err
		}

	}

	return nil
}

// ----------------------------------------------------------------------------
// region MISC
// ----------------------------------------------------------------------------

// Checks if an executable exists in PATH
func ExecExists(e string) bool {
	_, err := exec.LookPath(e)
	return err == nil
}

// Get ENV, or use fallback value
func GetEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
