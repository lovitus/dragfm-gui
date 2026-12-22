package endpoint

import "strings"

var shellArgumentEscapes = strings.NewReplacer(`'`, `'\''`, `\`, `'\\'`)

// QuoteShellArgument escapes quotes and backslashes outside quoted spans so
// both POSIX shells and fish preserve the exact argument.
func QuoteShellArgument(value string) string {
	return "'" + shellArgumentEscapes.Replace(value) + "'"
}

// bashStartup runs the login files in the interactive process itself. A
// non-interactive `bash -lc 'exec bash -i'` loses aliases, functions and shell
// options, and takes the wrong branch of profiles that inspect $-.
// Standard GNU Bash enters through ENV in --posix --login mode (the mechanism
// used by kitty/Ghostty). Restore normal Bash semantics before user profiles,
// while retaining the real login_shell flag and native logout behavior.
// Apple's system Bash disables that ENV path and retains the rcfile fallback.
func bashStartup(nonce, controlPath string) string {
	return `if [ "${__DRAGFM_BASH_LOGIN-}" = 1 ]; then
  builtin set +o posix
  if [ "${__DRAGFM_BASH_INHERIT_ERREXIT-}" != true ]; then
    builtin shopt -u inherit_errexit 2>/dev/null || :
  fi
  if [ "${__DRAGFM_BASH_ENV_SET-}" = true ]; then
    builtin export ENV="$__DRAGFM_BASH_ENV"
  else
    builtin unset ENV
  fi
  if [ "${__DRAGFM_BASH_HISTFILE_SET-}" != true ]; then
    HISTFILE=$HOME/.bash_history
    builtin export -n HISTFILE
  fi
  builtin unset __DRAGFM_BASH_LOGIN __DRAGFM_BASH_INIT_FILE __DRAGFM_BASH_INHERIT_ERREXIT
  builtin unset __DRAGFM_BASH_ENV __DRAGFM_BASH_ENV_SET __DRAGFM_BASH_HISTFILE_SET
fi
if [ -r /etc/profile ]; then . /etc/profile; fi
for __dragfm_profile in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
  if [ -r "$__dragfm_profile" ]; then
    . "$__dragfm_profile"
    break
  fi
done
unset __dragfm_profile
` + bashCWDHook(nonce, controlPath)
}

// bashAppleStartup is used as the temporary HOME's .bash_profile on Apple's
// Bash 3.2. A login shell must be allowed to perform its normal /etc/profile
// and user-profile lookup. The wrapper only redirects HOME back to the real
// account before sourcing the first real profile, then installs cwd tracking.
// This keeps login_shell and .bash_logout semantics while avoiding --rcfile,
// which would skip the user's login environment.
func bashAppleStartup(nonce, controlPath string) string {
	return `__dragfm_real_home=${__DRAGFM_REAL_HOME-}
if [ -z "$__dragfm_real_home" ]; then
  printf '%s\n' 'dragfm: real HOME was not provided' >&2
  return 1 2>/dev/null || exit 1
fi
export HOME="$__dragfm_real_home"
for __dragfm_profile in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
  if [ -r "$__dragfm_profile" ]; then
    . "$__dragfm_profile"
    break
  fi
done
unset __dragfm_profile __dragfm_real_home __DRAGFM_REAL_HOME
` + bashCWDHook(nonce, controlPath)
}

// zshStartup interposes only during startup. Each user file sees the user's
// ZDOTDIR (including changes made by an earlier file), and the final shell and
// its children never inherit the temporary wrapper directory.
func zshStartup(file, directory, nonce, controlPath string) string {
	body := `if [[ $__DRAGFM_ZDOTDIR_SET = 1 ]]; then
  export ZDOTDIR=$__DRAGFM_ZDOTDIR
else
  unset ZDOTDIR
fi
` + "if [[ -r ${ZDOTDIR-$HOME}/" + file + " ]]; then source \"${ZDOTDIR-$HOME}/" + file + "\"; fi\n"
	if file == ".zlogin" {
		return body + "unset __DRAGFM_ZDOTDIR __DRAGFM_ZDOTDIR_SET\n" + zshCWDHook(nonce, controlPath)
	}
	return body + `__DRAGFM_ZDOTDIR_SET=${+ZDOTDIR}
__DRAGFM_ZDOTDIR=${ZDOTDIR-}
` + "export ZDOTDIR=" + shellQuote(directory) + "\n"
}

// Base64 has the same no-argument encoder on Linux and macOS. Its line wraps
// remain inside the filtered frame (Go's decoder accepts CR/LF). No raw path
// bytes can terminate the OSC, and no platform-specific flags are needed.
func posixCWDHook(nonce string) string {
	return `__dragfm_emit_cwd(){ printf '\033]777;dragfm-cwd=v1;` + nonce + `;'; printf '%s' "$PWD" | command base64; printf '\007'; }
PS1='$(__dragfm_emit_cwd)'"${PS1-\$ }"
`
}

func cwdApplyHook(controlPath string) string {
	if controlPath == "" {
		return "__dragfm_apply_cwd(){ return 1; }\n"
	}
	// Consume a request before attempting cd. A failed navigation must not
	// silently take effect on a later prompt if the path is recreated.
	return `__dragfm_apply_cwd(){
  [ -r ` + QuoteShellArgument(controlPath) + ` ] || return 1
  local __dragfm_payload __dragfm_target
  __dragfm_payload=$(command cat ` + QuoteShellArgument(controlPath) + ` 2>/dev/null) || return 0
  command rm -f -- ` + QuoteShellArgument(controlPath) + ` || return 0
  __dragfm_target=${__dragfm_payload%?}
  case "$__dragfm_target" in
    /*) builtin cd -- "$__dragfm_target" || return 0 ;;
  esac
  return 0
}
`
}

func bashCWDHook(nonce, controlPath string) string {
	return cwdApplyHook(controlPath) + `__dragfm_emit_cwd(){ local __dragfm_status=$? __dragfm_ack=''; if __dragfm_apply_cwd; then __dragfm_ack='cd;'; fi; builtin printf '\033]777;dragfm-cwd=v1;` + nonce + `;%s' "$__dragfm_ack"; builtin printf '%s' "$PWD" | command base64; builtin printf '\007'; return "$__dragfm_status"; }
if (( BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1) )); then
  PROMPT_COMMAND+=(__dragfm_emit_cwd)
else
  PROMPT_COMMAND="${PROMPT_COMMAND-}"$'\n''__dragfm_emit_cwd'
fi
`
}

func zshCWDHook(nonce, controlPath string) string {
	return cwdApplyHook(controlPath) + `__dragfm_emit_cwd(){ local __dragfm_ack=''; if __dragfm_apply_cwd; then __dragfm_ack='cd;'; fi; builtin printf '\033]777;dragfm-cwd=v1;` + nonce + `;%s' "$__dragfm_ack"; builtin printf '%s' "$PWD" | command base64; builtin printf '\007'; }
autoload -Uz add-zsh-hook
add-zsh-hook precmd __dragfm_emit_cwd
`
}

func fishCWDHook(nonce, controlPath string) string {
	apply := "function __dragfm_apply_cwd; return 1; end; "
	if controlPath != "" {
		apply = `function __dragfm_apply_cwd
  test -r ` + QuoteShellArgument(controlPath) + `; or return 1
  set -l dragfm_payload (command cat ` + QuoteShellArgument(controlPath) + ` 2>/dev/null | string collect); or return 0
  command rm -f -- ` + QuoteShellArgument(controlPath) + `; or return 0
  set -l dragfm_target (string sub -e -1 -- "$dragfm_payload")
  if string match -q '/*' -- "$dragfm_target"
    builtin cd -- "$dragfm_target"
  end
  return 0
end
`
	}
	return apply + `function __dragfm_emit_cwd; set -l dragfm_status $status; set -l dragfm_ack ''; __dragfm_apply_cwd; and set dragfm_ack 'cd;'; printf '\033]777;dragfm-cwd=v1;` + nonce + `;%s' "$dragfm_ack"; printf '%s' "$PWD" | command base64; printf '\007'; return $dragfm_status; end; function __dragfm_prompt --on-event fish_prompt; __dragfm_emit_cwd; end`
}
