package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	"github.com/spf13/pflag"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

var (
	outputType  string
	outputFile  string
	ignoreDirs  string
	interactive bool
)

func main() {
	pflag.StringVarP(&outputType, "output", "o", "console", "输出方式: console(控制台), file(文件), clipboard(剪贴板)")
	pflag.StringVarP(&outputFile, "file", "f", "project_structure.txt", "当输出到文件时指定的文件名")
	pflag.StringVarP(&ignoreDirs, "ignore", "i", ".git,node_modules,__pycache__,bin,obj", "要忽略的目录，用逗号分隔")
	pflag.BoolVarP(&interactive, "interactive", "p", false, "交互模式，在截断文件内容前询问")
	pflag.Parse()

	// 获取目标目录
	var targetDir string
	if pflag.NArg() > 0 {
		targetDir = pflag.Arg(0)
	} else {
		targetDir = "."
	}

	// 获取绝对路径
	absPath, err := filepath.Abs(targetDir)
	if err != nil {
		fmt.Printf("错误: 无法获取目录路径 - %v\n", err)
		os.Exit(1)
	}

	// 检查目录是否存在
	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		fmt.Printf("错误: 目录不存在 - %s\n", absPath)
		os.Exit(1)
	}

	fmt.Printf("目标目录: %s\n", absPath)
	fmt.Printf("输出类型: %s\n", outputType)
	fmt.Printf("输出文件: %s\n", outputFile)
	fmt.Printf("交互模式: %v\n", interactive)

	// 生成项目结构
	content, err := generateProjectStructure(absPath)
	if err != nil {
		fmt.Printf("错误: 生成项目结构失败 - %v\n", err)
		os.Exit(1)
	}

	// 输出结果
	err = outputContent(content, outputType, outputFile)
	if err != nil {
		fmt.Printf("错误: 输出失败 - %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("项目结构已成功生成并输出到%s\n", getOutputDestination(outputType, outputFile))
}

func generateProjectStructure(rootDir string) (string, error) {
	var builder strings.Builder

	// 获取项目名称
	projectName := filepath.Base(rootDir)

	// 写入头部信息
	builder.WriteString(strings.Repeat("=", 50) + "\n")
	builder.WriteString(fmt.Sprintf("项目名称: %s\n", projectName))
	builder.WriteString(fmt.Sprintf("生成时间: %s\n", time.Now().Format("2006-01-02 15:04:05")))
	builder.WriteString(fmt.Sprintf("项目路径: %s\n", rootDir))
	builder.WriteString(strings.Repeat("=", 50) + "\n\n")

	// 生成目录树
	builder.WriteString("目录结构:\n")
	err := generateTree(&builder, rootDir, "", strings.Split(ignoreDirs, ","))
	if err != nil {
		return "", err
	}

	builder.WriteString("\n" + strings.Repeat("=", 50) + "\n\n")

	// 生成文件内容
	builder.WriteString("文件内容:\n\n")
	err = generateFileContents(&builder, rootDir, strings.Split(ignoreDirs, ","))
	if err != nil {
		return "", err
	}

	return builder.String(), nil
}

func generateTree(builder *strings.Builder, currentDir string, prefix string, ignoreList []string) error {
	entries, err := os.ReadDir(currentDir)
	if err != nil {
		return err
	}

	// 过滤掉忽略的目录和隐藏文件
	var filteredEntries []os.DirEntry
	for _, entry := range entries {
		if shouldIgnore(entry.Name(), ignoreList) {
			continue
		}
		filteredEntries = append(filteredEntries, entry)
	}

	for i, entry := range filteredEntries {
		isLast := i == len(filteredEntries)-1

		// 当前条目前缀
		if isLast {
			builder.WriteString(prefix + "└── " + entry.Name() + "\n")
		} else {
			builder.WriteString(prefix + "├── " + entry.Name() + "\n")
		}

		// 如果是目录，递归处理
		if entry.IsDir() {
			newPrefix := prefix
			if isLast {
				newPrefix += "    "
			} else {
				newPrefix += "│   "
			}
			err := generateTree(builder, filepath.Join(currentDir, entry.Name()), newPrefix, ignoreList)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func generateFileContents(builder *strings.Builder, currentDir string, ignoreList []string) error {
	return filepath.Walk(currentDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// 跳过忽略的目录
		if info.IsDir() && shouldIgnore(info.Name(), ignoreList) {
			return filepath.SkipDir
		}

		// 只处理普通文件
		if !info.IsDir() && !shouldIgnore(info.Name(), ignoreList) {
			// 跳过二进制文件和大文件
			if isBinaryFile(path) || info.Size() > 1024*1024 { // 1MB限制
				return nil
			}

			// 只处理文本文件
			if !isTextFile(path) {
				return nil
			}

			relativePath, _ := filepath.Rel(currentDir, path)
			builder.WriteString(fmt.Sprintf("文件: %s\n", relativePath))
			builder.WriteString(strings.Repeat("-", 40) + "\n")

			content, err := readFileContent(path)
			if err != nil {
				builder.WriteString(fmt.Sprintf("无法读取文件: %v\n", err))
			} else {
				builder.WriteString(content)
			}

			builder.WriteString("\n" + strings.Repeat("=", 50) + "\n\n")
		}

		return nil
	})
}

func readFileContent(filePath string) (string, error) {
	// 先尝试用UTF-8读取
	content, err := readFileWithEncoding(filePath, "utf8")
	if err == nil && isLikelyUTF8(content) {
		return processContentLines(content, filePath), nil
	}

	// 如果UTF-8读取失败或内容看起来不是UTF-8，尝试GBK
	content, err = readFileWithEncoding(filePath, "gbk")
	if err == nil {
		return processContentLines(content, filePath), nil
	}

	// 如果GBK也失败，尝试GB2312
	content, err = readFileWithEncoding(filePath, "gb2312")
	if err != nil {
		return "", fmt.Errorf("无法以UTF-8、GBK或GB2312编码读取文件: %v", err)
	}

	return processContentLines(content, filePath), nil
}

func readFileWithEncoding(filePath, encoding string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	var reader io.Reader = file

	// 根据编码选择合适的转换器
	switch encoding {
	case "gbk", "gb2312":
		// GBK和GB2312使用相同的解码器，因为GBK是GB2312的超集
		reader = transform.NewReader(file, simplifiedchinese.GBK.NewDecoder())
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}

	return string(data), nil
}

func processContentLines(content, filePath string) string {
	lines := strings.Split(content, "\n")
	if len(lines) <= 1500 {
		return content
	}

	if interactive {
		return askForTruncation(content, filePath, len(lines))
	}

	// 非交互模式，自动截断
	return limitContentLines(content, 1500)
}

func askForTruncation(content, filePath string, lineCount int) string {
	fmt.Printf("文件 %s 有 %d 行，超过1500行限制。\n", filePath, lineCount)
	fmt.Print("是否截断文件内容？(y/n/a - y:截断, n:不截断, a:全部自动截断): ")

	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))

	switch input {
	case "y", "yes":
		return limitContentLines(content, 1500)
	case "n", "no":
		return content
	case "a", "all":
		interactive = false // 关闭交互模式，后续文件自动截断
		return limitContentLines(content, 1500)
	default:
		fmt.Println("无效输入，默认截断文件内容。")
		return limitContentLines(content, 1500)
	}
}

func limitContentLines(content string, maxLines int) string {
	lines := strings.Split(content, "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		return strings.Join(lines, "\n") + fmt.Sprintf("\n... (文件内容过长，已从%d行截断到%d行)", len(lines)+maxLines, maxLines)
	}
	return content
}

func isLikelyUTF8(content string) bool {
	// 检查内容是否是有效的UTF-8
	return utf8.ValidString(content)
}

func isTextFile(filePath string) bool {
	textExts := []string{
		".txt", ".go", ".js", ".jsx", ".ts", ".tsx", ".java", ".c", ".cpp", ".h", ".hpp",
		".py", ".rb", ".php", ".html", ".htm", ".css", ".scss", ".less",
		".xml", ".json", ".yaml", ".yml", ".md", ".rst",
		".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd",
		".ini", ".cfg", ".conf", ".properties", ".toml",
		".cs", ".vb", ".fs", ".rs", ".swift", ".kt", ".scala",
		".lua", ".pl", ".pm", ".r", ".m", ".asm", ".s",
		".vue", ".svelte", ".elm",
		".tex", ".bib",
		".log", ".out",
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	for _, textExt := range textExts {
		if ext == textExt {
			return true
		}
	}

	// 如果没有扩展名，也尝试读取
	if ext == "" {
		return true
	}

	return false
}

func shouldIgnore(name string, ignoreList []string) bool {
	// 忽略隐藏文件和系统文件
	if strings.HasPrefix(name, ".") && name != "." && name != ".." {
		return true
	}

	for _, ignore := range ignoreList {
		if strings.TrimSpace(ignore) == name {
			return true
		}
	}

	return false
}

func isBinaryFile(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	binaryExts := []string{
		".exe", ".dll", ".so", ".dylib", ".bin",
		".jpg", ".jpeg", ".png", ".gif", ".bmp", ".ico", ".svg", ".webp", ".psd", ".ai",
		".pdf", ".zip", ".rar", ".tar", ".gz", ".7z", ".bz2", ".xz",
		".mp3", ".mp4", ".avi", ".mov", ".wmv", ".flv", ".mkv", ".webm",
		".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".odp",
		".class", ".jar", ".war", ".ear",
		".o", ".obj", ".lib", ".a", ".dylib", ".so",
		".pyc", ".pyo", ".pyd", ".pyz",
		".db", ".sqlite", ".mdb", ".accdb",
		".ttf", ".otf", ".woff", ".woff2",
	}

	for _, bext := range binaryExts {
		if ext == bext {
			return true
		}
	}

	return false
}

func outputContent(content, outputType, outputFile string) error {
	switch outputType {
	case "console", "c":
		fmt.Println(content)
		return nil

	case "file", "f":
		file, err := os.Create(outputFile)
		if err != nil {
			return err
		}
		defer file.Close()

		_, err = file.WriteString(content)
		return err

	case "clipboard", "clip", "cb":
		err := clipboard.WriteAll(content)
		if err != nil {
			return fmt.Errorf("剪贴板写入失败: %v", err)
		}
		return nil

	default:
		return fmt.Errorf("不支持的输出类型: %s", outputType)
	}
}

func getOutputDestination(outputType, outputFile string) string {
	switch outputType {
	case "console", "c":
		return "控制台"
	case "file", "f":
		return "文件: " + outputFile
	case "clipboard", "clip", "cb":
		return "剪贴板"
	default:
		return "未知"
	}
}
