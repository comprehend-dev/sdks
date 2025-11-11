package telemetry

import (
	"regexp"
	"strings"
)

// TokenType represents the type of SQL token
type TokenType int

const (
	TokenKeyword TokenType = iota
	TokenIdentifier
	TokenIDQuote
	TokenString
	TokenComment
	TokenPunct
	TokenOperator
	TokenWhitespace
	TokenUnknown
)

// Token represents a SQL token with type and value
type Token struct {
	Type  TokenType
	Value string
}

// SQLAnalysisResult contains the result of SQL analysis
type SQLAnalysisResult struct {
	TableOperations  map[string][]string
	NormalizedQuery  string
	PresentableQuery string
}

// SQL keywords for classification
var keywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "INSERT": true, "REPLACE": true,
	"INTO": true, "VALUES": true, "DELETE": true, "UPDATE": true, "MERGE": true,
	"SET": true, "JOIN": true, "LEFT": true, "RIGHT": true, "FULL": true,
	"OUTER": true, "INNER": true, "ON": true, "AS": true, "AND": true,
	"OR": true, "NOT": true, "IS": true, "NULL": true, "IN": true,
	"WITH": true, "RECURSIVE": true, "UNION": true, "ALL": true, "GROUP": true,
	"BY": true, "HAVING": true, "ORDER": true, "LIMIT": true, "OFFSET": true,
	"LATERAL": true, "USING": true,
}

// SQL tokenization regex pattern
var tokenRegex = regexp.MustCompile(
	`(--[^\n]*|\/\*[\s\S]*?\*\/)|('[^']*')|("(?:[^"]*)"|` + "`[^`]*`" + `)|(\[[^\]]+\])|(\b[a-zA-Z_][\w$]*\b)|([(),;])|(<=|>=|<>|!=|=|<|>)|(\s+)|(\S)`,
)

// tokenizeSQL tokenizes SQL string into tokens
func tokenizeSQL(sql string) []Token {
	tokens := []Token{}
	matches := tokenRegex.FindAllStringSubmatch(sql, -1)

	for _, match := range matches {
		// Comment (group 1)
		if match[1] != "" {
			tokens = append(tokens, Token{Type: TokenComment, Value: match[1]})
		} else if match[2] != "" {
			// Single quoted string literal (group 2)
			tokens = append(tokens, Token{Type: TokenString, Value: match[2]})
		} else if match[3] != "" {
			// Quoted identifier (group 3) - handles double quotes, backticks, brackets
			quoted := match[3]
			if strings.HasPrefix(quoted, `"`) {
				tokens = append(tokens, Token{Type: TokenIDQuote, Value: `"`})
				tokens = append(tokens, Token{Type: TokenIdentifier, Value: quoted[1 : len(quoted)-1]})
				tokens = append(tokens, Token{Type: TokenIDQuote, Value: `"`})
			} else if strings.HasPrefix(quoted, "`") {
				tokens = append(tokens, Token{Type: TokenIDQuote, Value: "`"})
				tokens = append(tokens, Token{Type: TokenIdentifier, Value: quoted[1 : len(quoted)-1]})
				tokens = append(tokens, Token{Type: TokenIDQuote, Value: "`"})
			}
		} else if match[4] != "" {
			// Bracket quoted identifier (group 4)
			tokens = append(tokens, Token{Type: TokenIDQuote, Value: "["})
			tokens = append(tokens, Token{Type: TokenIdentifier, Value: match[4][1 : len(match[4])-1]})
			tokens = append(tokens, Token{Type: TokenIDQuote, Value: "]"})
		} else if match[5] != "" {
			// Word - classify as keyword or identifier (group 5)
			word := match[5]
			if keywords[strings.ToUpper(word)] {
				tokens = append(tokens, Token{Type: TokenKeyword, Value: word})
			} else {
				tokens = append(tokens, Token{Type: TokenIdentifier, Value: word})
			}
		} else if match[6] != "" {
			// Punctuation (group 6)
			tokens = append(tokens, Token{Type: TokenPunct, Value: match[6]})
		} else if match[7] != "" {
			// Operator (group 7)
			tokens = append(tokens, Token{Type: TokenOperator, Value: match[7]})
		} else if match[8] != "" {
			// Whitespace (group 8)
			tokens = append(tokens, Token{Type: TokenWhitespace, Value: match[8]})
		} else if match[9] != "" {
			// Unknown character (group 9)
			tokens = append(tokens, Token{Type: TokenUnknown, Value: match[9]})
		}
	}

	return tokens
}

// hasBalancedParens checks if parentheses are balanced between start and end indices
func hasBalancedParens(tokens []Token, start, end int) bool {
	balance := 0
	for i := start; i < end && i < len(tokens); i++ {
		token := tokens[i]
		if token.Type == TokenPunct {
			if token.Value == "(" {
				balance++
			} else if token.Value == ")" {
				balance--
			}
		}

		// Early exit: unbalanced in wrong direction
		if balance < 0 {
			return false
		}
	}
	return balance == 0
}

// operationContext tracks the current SQL operation context
type operationContext struct {
	ops []string
	at  int
}

// analyzeSQLTokens analyzes tokens to extract table operations and create normalized query
func analyzeSQLTokens(tokens []Token) (map[string][]string, string) {
	aliasNames := make(map[string]bool)
	tableOps := make(map[string]map[string]bool)
	var normalizedTokens []string

	var currentOp *operationContext
	lastTokenType := ""

	appendToken := func(val string, tokenType string) {
		if len(normalizedTokens) > 0 && tokenType != "punct" && lastTokenType != "punct" {
			normalizedTokens = append(normalizedTokens, " ")
		}
		normalizedTokens = append(normalizedTokens, val)
		lastTokenType = tokenType
	}

	for i := 0; i < len(tokens); {
		token := tokens[i]

		// Record operation context
		tokenValueUpper := strings.ToUpper(token.Value)
		if token.Type == TokenKeyword && (tokenValueUpper == "SELECT" || tokenValueUpper == "INSERT" || tokenValueUpper == "UPDATE" || tokenValueUpper == "DELETE") {
			currentOp = &operationContext{ops: []string{tokenValueUpper}, at: i}
		} else if token.Type == TokenKeyword && tokenValueUpper == "USING" {
			currentOp = &operationContext{ops: []string{"SELECT"}, at: i}
		} else if token.Type == TokenKeyword && tokenValueUpper == "REPLACE" {
			currentOp = &operationContext{ops: []string{"INSERT", "UPDATE"}, at: i}
		} else if token.Type == TokenKeyword && tokenValueUpper == "MERGE" {
			// Look ahead for INSERT/UPDATE/DELETE operations
			sawInsert, sawUpdate, sawDelete := false, false, false
			for j := i + 1; j < len(tokens); j++ {
				if tokens[j].Type == TokenKeyword {
					kw := strings.ToUpper(tokens[j].Value)
					if kw == "INSERT" {
						sawInsert = true
					} else if kw == "UPDATE" {
						sawUpdate = true
					} else if kw == "DELETE" {
						sawDelete = true
					}
				}
			}

			currentOp = &operationContext{ops: []string{}, at: i}
			if sawInsert {
				currentOp.ops = append(currentOp.ops, "INSERT")
			}
			if sawUpdate {
				currentOp.ops = append(currentOp.ops, "UPDATE")
			}
			if sawDelete {
				currentOp.ops = append(currentOp.ops, "DELETE")
			}
		}

		// Detect CTE-style alias: <identifier> AS (
		if token.Type == TokenIdentifier &&
			i+2 < len(tokens) &&
			tokens[i+1].Type == TokenKeyword && strings.ToUpper(tokens[i+1].Value) == "AS" &&
			tokens[i+2].Type == TokenPunct && tokens[i+2].Value == "(" {

			alias := strings.ToLower(token.Value)
			aliasNames[alias] = true
			appendToken(token.Value, "identifier")
			appendToken("AS", "keyword")
			appendToken("(", "punct")
			i += 3
			continue
		}

		// Detect AS <alias> (table aliases, subquery aliases, etc.)
		if token.Type == TokenKeyword && strings.ToUpper(token.Value) == "AS" &&
			i+1 < len(tokens) && tokens[i+1].Type == TokenIdentifier {

			alias := strings.ToLower(tokens[i+1].Value)
			aliasNames[alias] = true
			appendToken(token.Value, "keyword")
			appendToken(tokens[i+1].Value, "identifier")
			i += 2
			continue
		}

		// Record table name if in FROM, JOIN, INTO, UPDATE, USING
		if token.Type == TokenKeyword &&
			(tokenValueUpper == "FROM" || tokenValueUpper == "JOIN" || tokenValueUpper == "INTO" || tokenValueUpper == "UPDATE" || tokenValueUpper == "USING") &&
			i+1 < len(tokens) && tokens[i+1].Type == TokenIdentifier &&
			!((tokenValueUpper == "FROM" || tokenValueUpper == "JOIN" || tokenValueUpper == "USING") && i+2 < len(tokens) && tokens[i+2].Value == "(") {

			table := strings.ToLower(tokens[i+1].Value)
			if currentOp != nil && !aliasNames[table] && hasBalancedParens(tokens, currentOp.at, i) {
				if tableOps[table] == nil {
					tableOps[table] = make(map[string]bool)
				}
				for _, op := range currentOp.ops {
					tableOps[table][op] = true
				}
			}
		}

		// Normalize IN (...) clauses
		if token.Type == TokenKeyword && tokenValueUpper == "IN" &&
			i+1 < len(tokens) && tokens[i+1].Value == "(" &&
			i+2 < len(tokens) {

			appendToken("IN", "keyword")
			appendToken("(", "punct")

			firstInside := tokens[i+2]
			if firstInside.Type == TokenKeyword {
				// Subquery → parse normally
				i += 2
				continue
			} else {
				// Literal list → collapse
				appendToken("...", "identifier")

				// Skip until matching ')'
				depth := 1
				j := i + 3
				for j < len(tokens) && depth > 0 {
					if tokens[j].Value == "(" {
						depth++
					} else if tokens[j].Value == ")" {
						depth--
					}
					j++
				}

				appendToken(")", "punct")
				i = j
				continue
			}
		}

		// Normalize VALUES (...) clauses
		if token.Type == TokenKeyword && tokenValueUpper == "VALUES" &&
			i+1 < len(tokens) && tokens[i+1].Value == "(" {

			appendToken("VALUES", "keyword")
			appendToken("(", "punct")
			appendToken("...", "identifier")
			appendToken(")", "punct")

			// Skip all VALUES tuples including comma-separated ones
			depth := 0
			j := i + 1
			for j < len(tokens) {
				if tokens[j].Value == "(" {
					depth++
				} else if tokens[j].Value == ")" {
					depth--
					if depth == 0 {
						// Check if there's a comma after this closing paren (more tuples)
						k := j + 1
						for k < len(tokens) && (tokens[k].Type == TokenWhitespace || tokens[k].Type == TokenComment) {
							k++
						}
						if k < len(tokens) && tokens[k].Value == "," {
							// More tuples, continue skipping
							j = k + 1
							continue
						} else {
							// No more tuples, we're done
							break
						}
					}
				}
				j++
			}

			i = j + 1
			continue
		}

		// Process token for normalization
		if token.Type == TokenWhitespace || token.Type == TokenComment || token.Type == TokenIDQuote {
			// Skip whitespace, comments, and quote characters
		} else if token.Type == TokenKeyword {
			// Normalize to uppercase
			appendToken(strings.ToUpper(token.Value), "keyword")
		} else if token.Type == TokenIdentifier {
			// Normalize to lowercase
			appendToken(strings.ToLower(token.Value), "identifier")
		} else {
			appendToken(token.Value, "other")
		}

		i++
	}

	// Convert sets to slices
	result := make(map[string][]string)
	for table, ops := range tableOps {
		opList := []string{}
		for op := range ops {
			opList = append(opList, op)
		}
		result[table] = opList
	}

	return result, strings.Join(normalizedTokens, "")
}

// AnalyzeSQL analyzes SQL to extract table operations and create normalized/presentable versions.
//
// Performs a rough tokenization of the SQL, extracts the tables involved and the operations on them, and
// produces two versions of the query:
// - A normalized version for hashing purposes that does not account for whitespace, comments, and collapses
//   IN clauses and VALUES clauses that might cause a cardinality explosion.
// - A presentable version that only does the IN clause and VALUES clause collapsing
func AnalyzeSQL(sql string) SQLAnalysisResult {
	semanticTokens := []Token{}
	presentableTokens := []Token{}

	// State for presentable query processing
	seekingInParen := false
	analyzingIn := false
	skippingIn := false
	seekingValuesParen := false
	skippingValues := false
	lookingForCommaOrEnd := false
	valuesDepth := 0
	skippedWhitespace := []Token{}

	for _, token := range tokenizeSQL(sql) {
		// Build semantic tokens (for normalization)
		if token.Type == TokenWhitespace || token.Type == TokenComment || token.Type == TokenIDQuote {
			// Skip
		} else if token.Type == TokenKeyword {
			// Normalize to uppercase
			semanticTokens = append(semanticTokens, Token{Type: TokenKeyword, Value: strings.ToUpper(token.Value)})
		} else if token.Type == TokenIdentifier {
			// Normalize to lowercase
			semanticTokens = append(semanticTokens, Token{Type: TokenIdentifier, Value: strings.ToLower(token.Value)})
		} else {
			semanticTokens = append(semanticTokens, token)
		}

		// Build presentable tokens (with VALUES/IN collapsing)
		if seekingInParen {
			// We saw IN, and now look for an opening (. Skip whitespace/comments, bail if anything else.
			presentableTokens = append(presentableTokens, token)
			if token.Type == TokenComment || token.Type == TokenWhitespace {
				// Continue
			} else if token.Type == TokenPunct {
				seekingInParen = false
				analyzingIn = token.Value == "("
			} else {
				seekingInParen = false
			}
		} else if analyzingIn {
			// We saw the opening paren of an IN. Pass over whitespace and comments. If we see a
			// keyword we know it's not something to collapse, it's a sub-query. Otherwise, we
			// enter skipping mode.
			if token.Type == TokenComment || token.Type == TokenWhitespace {
				presentableTokens = append(presentableTokens, token)
			} else if token.Type == TokenKeyword || token.Type == TokenPunct {
				presentableTokens = append(presentableTokens, token)
				analyzingIn = false
			} else {
				analyzingIn = false
				skippingIn = true
				presentableTokens = append(presentableTokens, Token{Type: TokenUnknown, Value: "..."})
			}
		} else if skippingIn {
			// Omit tokens until a closing ).
			if token.Type == TokenPunct && token.Value == ")" {
				presentableTokens = append(presentableTokens, token)
				skippingIn = false
			}
		} else if seekingValuesParen {
			// We saw VALUES, and now look for an opening (. Skip whitespace/comments, bail if anything else.
			if token.Type == TokenComment || token.Type == TokenWhitespace {
				presentableTokens = append(presentableTokens, token)
			} else if token.Type == TokenPunct {
				if token.Value == "(" {
					// Just add the opening paren, "..." and closing paren - preserve original spacing
					presentableTokens = append(presentableTokens, token)
					presentableTokens = append(presentableTokens, Token{Type: TokenUnknown, Value: "..."})
					presentableTokens = append(presentableTokens, Token{Type: TokenPunct, Value: ")"})
					seekingValuesParen = false
					skippingValues = true
					valuesDepth = 1
				} else {
					// Not what we expected, go back to normal processing
					presentableTokens = append(presentableTokens, token)
					seekingValuesParen = false
				}
			} else {
				// Not what we expected, go back to normal processing
				presentableTokens = append(presentableTokens, token)
				seekingValuesParen = false
			}
		} else if skippingValues {
			// Skip everything until we've consumed all VALUES tuples
			if token.Type == TokenPunct {
				if token.Value == "(" {
					valuesDepth++
				} else if token.Value == ")" {
					valuesDepth--
					if valuesDepth == 0 {
						// This closes a tuple, check for comma indicating more tuples
						lookingForCommaOrEnd = true
						skippingValues = false
					}
				}
			}
		} else if lookingForCommaOrEnd {
			// After closing a VALUES tuple, look for comma (more tuples) or end of VALUES
			if token.Type == TokenComment || token.Type == TokenWhitespace {
				// Collect whitespace/comments while looking for comma or end
				skippedWhitespace = append(skippedWhitespace, token)
			} else if token.Type == TokenPunct {
				if token.Value == "," {
					// More tuples coming, clear skipped whitespace and continue skipping
					skippedWhitespace = []Token{}
					lookingForCommaOrEnd = false
					skippingValues = true
				} else {
					// Not a comma, so VALUES clause is done
					// Add back the skipped whitespace, then the current token
					presentableTokens = append(presentableTokens, skippedWhitespace...)
					presentableTokens = append(presentableTokens, token)
					skippedWhitespace = []Token{}
					lookingForCommaOrEnd = false
				}
			} else {
				// VALUES clause is done, resume normal processing
				// Add back the skipped whitespace, then the current token
				presentableTokens = append(presentableTokens, skippedWhitespace...)
				presentableTokens = append(presentableTokens, token)
				skippedWhitespace = []Token{}
				lookingForCommaOrEnd = false
			}
		} else {
			presentableTokens = append(presentableTokens, token)
			tokenValueUpper := strings.ToUpper(token.Value)
			seekingInParen = token.Type == TokenKeyword && tokenValueUpper == "IN"
			seekingValuesParen = token.Type == TokenKeyword && tokenValueUpper == "VALUES"
		}
	}

	// Analyze semantic tokens for table operations
	tableOperations, normalizedQuery := analyzeSQLTokens(semanticTokens)

	// Build presentable query
	var presentableBuilder strings.Builder
	for _, token := range presentableTokens {
		presentableBuilder.WriteString(token.Value)
	}

	return SQLAnalysisResult{
		TableOperations:  tableOperations,
		NormalizedQuery:  normalizedQuery,
		PresentableQuery: presentableBuilder.String(),
	}
}
