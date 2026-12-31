package cn.edu.gzist.webvpn.ui

import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.edu.gzist.webvpn.R
import cn.edu.gzist.webvpn.ui.theme.WebVpnColors
import cn.edu.gzist.webvpn.ui.theme.WebVpnTheme

@Composable
fun LoginScreen(
    state: LoginUiState,
    onUsernameChange: (String) -> Unit,
    onPasswordChange: (String) -> Unit,
    onCaptchaChange: (String) -> Unit,
    onRememberAccountChange: (Boolean) -> Unit,
    onLoginClick: () -> Unit,
    onRefreshCaptcha: () -> Unit,
    onConfirmContinue: () -> Unit,
    onCancelConfirm: () -> Unit,
) {
    val focusManager = LocalFocusManager.current
    val scrollState = rememberScrollState()
    val captchaFocusRequester = remember { FocusRequester() }
    var passwordVisible by rememberSaveable { mutableStateOf(false) }
    var showHelpDialog by rememberSaveable { mutableStateOf(false) }

    LaunchedEffect(state.captchaFocusTick) {
        if (state.captchaFocusTick > 0 && state.showCaptcha && state.captchaFieldError != null) {
            withFrameNanos { }
            runCatching { captchaFocusRequester.requestFocus() }
        }
    }

    val submit: () -> Unit = {
        focusManager.clearFocus()
        onLoginClick()
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(
                Brush.verticalGradient(
                    listOf(
                        WebVpnColors.Sky50,
                        WebVpnColors.Sky100,
                        Color.White,
                    ),
                ),
            ),
    ) {
        LoginBackdrop(Modifier.matchParentSize())
        Column(
            modifier = Modifier
                .fillMaxSize()
                .systemBarsPadding()
                .imePadding()
                .verticalScroll(scrollState)
                .padding(horizontal = 22.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Spacer(Modifier.height(30.dp))
            BrandHeader()
            Spacer(Modifier.height(22.dp))
            LoginFormCard(
                state = state,
                passwordVisible = passwordVisible,
                onPasswordVisibleChange = { passwordVisible = !passwordVisible },
                onUsernameChange = onUsernameChange,
                onPasswordChange = onPasswordChange,
                onCaptchaChange = onCaptchaChange,
                onRememberAccountChange = onRememberAccountChange,
                onRefreshCaptcha = onRefreshCaptcha,
                onShowHelp = { showHelpDialog = true },
                onSubmit = submit,
                captchaFocusRequester = captchaFocusRequester,
            )
            Spacer(Modifier.height(16.dp))
            SecurityNote()
            Spacer(Modifier.height(22.dp))
        }
    }

    if (showHelpDialog) {
        HelpDialog(onDismiss = { showHelpDialog = false })
    }
    if (state.showConfirmDialog) {
        ConfirmLoginDialog(
            confirming = state.confirmInProgress,
            onConfirm = onConfirmContinue,
            onDismiss = onCancelConfirm,
        )
    }
}

@Composable
private fun LoginBackdrop(modifier: Modifier = Modifier) {
    Canvas(modifier = modifier) {
        drawCircle(
            color = WebVpnColors.Sky200.copy(alpha = 0.45f),
            radius = size.minDimension * 0.38f,
            center = Offset(size.width * 0.95f, size.height * 0.06f),
        )
        drawCircle(
            color = WebVpnColors.Sky200.copy(alpha = 0.35f),
            radius = size.minDimension * 0.30f,
            center = Offset(size.width * 0.02f, size.height * 0.78f),
        )
        drawCircle(
            color = WebVpnColors.CtaTint.copy(alpha = 0.55f),
            radius = size.minDimension * 0.16f,
            center = Offset(size.width * 0.88f, size.height * 0.86f),
        )
    }
}

@Composable
private fun BrandHeader() {
    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            modifier = Modifier
                .size(80.dp)
                .shadow(
                    elevation = 12.dp,
                    shape = RoundedCornerShape(26.dp),
                    ambientColor = WebVpnColors.Primary.copy(alpha = 0.24f),
                    spotColor = WebVpnColors.Primary.copy(alpha = 0.24f),
                )
                .clip(RoundedCornerShape(26.dp))
                .background(Color.White)
                .border(2.dp, Color(0xFFD6EBFA), RoundedCornerShape(26.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Image(
                painter = painterResource(R.drawable.ic_shield_check),
                contentDescription = "广理 WebVPN 标志",
                modifier = Modifier.size(46.dp),
            )
            Box(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .offset(x = (-10).dp, y = (-10).dp)
                    .size(13.dp)
                    .clip(CircleShape)
                    .background(WebVpnColors.Cta)
                    .border(2.dp, Color.White, CircleShape),
            )
        }
        Spacer(Modifier.height(16.dp))
        Text(
            text = "广州理工学院",
            style = MaterialTheme.typography.labelLarge,
            color = WebVpnColors.Primary,
            fontWeight = FontWeight.SemiBold,
            letterSpacing = 2.sp,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = "WebVPN 远程访问",
            style = MaterialTheme.typography.headlineLarge,
            color = WebVpnColors.TextPrimary,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(8.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                modifier = Modifier
                    .size(6.dp)
                    .clip(CircleShape)
                    .background(WebVpnColors.Cta),
            )
            Spacer(Modifier.width(6.dp))
            Text(
                text = "安全接入校园网资源",
                style = MaterialTheme.typography.bodyMedium,
                color = WebVpnColors.TextSecondary,
            )
        }
    }
}

@Composable
private fun LoginFormCard(
    state: LoginUiState,
    passwordVisible: Boolean,
    onPasswordVisibleChange: () -> Unit,
    onUsernameChange: (String) -> Unit,
    onPasswordChange: (String) -> Unit,
    onCaptchaChange: (String) -> Unit,
    onRememberAccountChange: (Boolean) -> Unit,
    onRefreshCaptcha: () -> Unit,
    onShowHelp: () -> Unit,
    onSubmit: () -> Unit,
    captchaFocusRequester: FocusRequester,
) {
    val focusManager = LocalFocusManager.current
    val cardShape = RoundedCornerShape(30.dp)
    Column(
        modifier = Modifier
            .widthIn(max = 440.dp)
            .fillMaxWidth()
            .shadow(
                elevation = 18.dp,
                shape = cardShape,
                ambientColor = WebVpnColors.Primary.copy(alpha = 0.12f),
                spotColor = WebVpnColors.Primary.copy(alpha = 0.16f),
            )
            .clip(cardShape)
            .background(Color.White)
            .border(1.5.dp, Color(0xFFD6EAF8), cardShape)
            .padding(horizontal = 20.dp, vertical = 24.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "账号登录",
                style = MaterialTheme.typography.titleLarge,
                color = WebVpnColors.TextPrimary,
            )
            Spacer(Modifier.weight(1f))
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(WebVpnColors.CtaTint)
                    .padding(horizontal = 10.dp, vertical = 5.dp),
            ) {
                Text(
                    text = "统一身份认证",
                    style = MaterialTheme.typography.labelSmall,
                    color = Color(0xFF166534),
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
        Spacer(Modifier.height(4.dp))
        Text(
            text = "使用学号 / 工号登录广理 WebVPN",
            style = MaterialTheme.typography.bodySmall,
            color = WebVpnColors.TextSecondary,
        )
        Spacer(Modifier.height(18.dp))

        WebVpnTextField(
            value = state.username,
            onValueChange = onUsernameChange,
            label = "学号 / 工号",
            placeholder = "请输入学号或工号",
            leadingIcon = R.drawable.ic_person,
            error = state.usernameError,
            enabled = !state.isLoading,
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Text,
                imeAction = ImeAction.Next,
            ),
            keyboardActions = KeyboardActions(
                onNext = { focusManager.moveFocus(FocusDirection.Down) },
            ),
            modifier = Modifier.testTag("usernameInput"),
        )
        Spacer(Modifier.height(12.dp))

        WebVpnTextField(
            value = state.password,
            onValueChange = onPasswordChange,
            label = "密码",
            placeholder = "请输入密码",
            leadingIcon = R.drawable.ic_lock,
            trailingIcon = {
                IconButton(
                    onClick = onPasswordVisibleChange,
                    enabled = !state.isLoading,
                ) {
                    Icon(
                        painter = painterResource(
                            if (passwordVisible) R.drawable.ic_eye_off else R.drawable.ic_eye,
                        ),
                        contentDescription = if (passwordVisible) "隐藏密码" else "显示密码",
                    )
                }
            },
            visualTransformation = if (passwordVisible) {
                VisualTransformation.None
            } else {
                PasswordVisualTransformation()
            },
            error = state.passwordError,
            enabled = !state.isLoading,
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Password,
                imeAction = if (state.showCaptcha) ImeAction.Next else ImeAction.Done,
            ),
            keyboardActions = KeyboardActions(
                onNext = { focusManager.moveFocus(FocusDirection.Down) },
                onDone = { onSubmit() },
            ),
            modifier = Modifier.testTag("passwordInput"),
        )

        AnimatedVisibility(
            visible = state.showCaptcha,
            enter = expandVertically(
                animationSpec = tween(220),
                expandFrom = Alignment.Top,
            ) + fadeIn(tween(180)),
            exit = shrinkVertically(
                animationSpec = tween(180),
                shrinkTowards = Alignment.Top,
            ) + fadeOut(tween(120)),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 12.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CaptchaImageBox(state = state, onRefresh = onRefreshCaptcha)
                    Spacer(Modifier.width(8.dp))
                    TextButton(
                        onClick = onRefreshCaptcha,
                        enabled = !state.captchaLoading && !state.isLoading,
                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                    ) {
                        Icon(
                            painter = painterResource(R.drawable.ic_refresh),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Text(
                            text = "换一张",
                            style = MaterialTheme.typography.labelLarge,
                        )
                    }
                    Spacer(Modifier.weight(1f))
                    if (state.captchaError != null) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Icon(
                                painter = painterResource(R.drawable.ic_warning),
                                contentDescription = null,
                                tint = WebVpnColors.ErrorText,
                                modifier = Modifier.size(14.dp),
                            )
                            Spacer(Modifier.width(4.dp))
                            Text(
                                text = "验证码加载失败",
                                style = MaterialTheme.typography.labelSmall,
                                color = WebVpnColors.ErrorText,
                            )
                        }
                    }
                }
                Spacer(Modifier.height(10.dp))
                WebVpnTextField(
                    value = state.captcha,
                    onValueChange = onCaptchaChange,
                    label = "验证码",
                    placeholder = "请输入图中字符",
                    error = state.captchaFieldError,
                    enabled = !state.isLoading,
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Ascii,
                        imeAction = ImeAction.Done,
                    ),
                    keyboardActions = KeyboardActions(onDone = { onSubmit() }),
                    modifier = Modifier
                        .focusRequester(captchaFocusRequester)
                        .testTag("captchaInput"),
                )
            }
        }

        AnimatedContent(
            targetState = state.errorMessage,
            transitionSpec = { fadeIn(tween(180)) togetherWith fadeOut(tween(120)) },
            label = "loginError",
            modifier = Modifier.fillMaxWidth(),
        ) { message ->
            if (message != null) {
                Column(Modifier.padding(top = 10.dp)) {
                    ErrorBanner(message)
                }
            }
        }

        Spacer(Modifier.height(4.dp))
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                modifier = Modifier
                    .weight(1f)
                    .clip(RoundedCornerShape(12.dp))
                    .toggleable(
                        value = state.rememberAccount,
                        enabled = !state.isLoading,
                        role = Role.Checkbox,
                        onValueChange = onRememberAccountChange,
                    ),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Checkbox(
                    checked = state.rememberAccount,
                    onCheckedChange = null,
                    enabled = !state.isLoading,
                    colors = CheckboxDefaults.colors(
                        checkedColor = WebVpnColors.Primary,
                        checkmarkColor = Color.White,
                        uncheckedColor = WebVpnColors.Outline,
                        disabledCheckedColor = WebVpnColors.Primary.copy(alpha = 0.4f),
                        disabledUncheckedColor = WebVpnColors.Outline.copy(alpha = 0.4f),
                    ),
                    modifier = Modifier.padding(start = 2.dp, end = 4.dp),
                )
                Text(
                    text = "记住账号",
                    style = MaterialTheme.typography.bodyMedium,
                    color = WebVpnColors.TextSecondary,
                )
            }
            TextButton(
                onClick = onShowHelp,
                enabled = !state.isLoading,
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
            ) {
                Text(
                    text = "登录帮助",
                    style = MaterialTheme.typography.bodyMedium,
                    color = WebVpnColors.Primary,
                    fontWeight = FontWeight.Medium,
                )
            }
        }

        Spacer(Modifier.height(10.dp))
        LoginButton(state = state, onClick = onSubmit)
    }
}

@Composable
private fun CaptchaImageBox(state: LoginUiState, onRefresh: () -> Unit) {
    val shape = RoundedCornerShape(12.dp)
    Box(
        modifier = Modifier
            .size(width = 128.dp, height = 48.dp)
            .clip(shape)
            .background(Color.White)
            .border(
                width = 1.5.dp,
                color = if (state.captchaError != null) {
                    WebVpnColors.ErrorBorder
                } else {
                    WebVpnColors.Sky200
                },
                shape = shape,
            )
            .clickable(
                enabled = !state.captchaLoading,
                onClickLabel = "刷新验证码",
                role = Role.Button,
                onClick = onRefresh,
            )
            .testTag("captchaImage"),
        contentAlignment = Alignment.Center,
    ) {
        when {
            state.captchaLoading -> {
                CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    color = WebVpnColors.Primary,
                    strokeWidth = 2.dp,
                )
            }

            state.captchaImage != null -> {
                val bitmap = remember(state.captchaImage) {
                    state.captchaImage.asImageBitmap()
                }
                Image(
                    bitmap = bitmap,
                    contentDescription = "验证码图片",
                    contentScale = ContentScale.Fit,
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(2.dp),
                )
            }

            else -> {
                Text(
                    text = "加载失败\n点击重试",
                    style = MaterialTheme.typography.labelSmall.copy(lineHeight = 14.sp),
                    color = WebVpnColors.ErrorText,
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

@Composable
private fun ErrorBanner(message: String) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .semantics {
                liveRegion = LiveRegionMode.Polite
                this.contentDescription = message
            }
            .clip(RoundedCornerShape(14.dp))
            .background(WebVpnColors.ErrorBg)
            .border(1.dp, WebVpnColors.ErrorBorder, RoundedCornerShape(14.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Icon(
            painter = painterResource(R.drawable.ic_warning),
            contentDescription = null,
            tint = WebVpnColors.ErrorText,
            modifier = Modifier.size(18.dp),
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = message,
            style = MaterialTheme.typography.bodyMedium,
            color = WebVpnColors.ErrorText,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun LoginButton(state: LoginUiState, onClick: () -> Unit) {
    val enabled = !state.isLoading && state.cooldownSeconds == 0
    val shape = RoundedCornerShape(18.dp)
    Button(
        onClick = onClick,
        enabled = enabled,
        shape = shape,
        modifier = Modifier
            .fillMaxWidth()
            .height(56.dp)
            .shadow(
                elevation = if (enabled) 8.dp else 0.dp,
                shape = shape,
                ambientColor = WebVpnColors.Cta.copy(alpha = 0.28f),
                spotColor = WebVpnColors.Cta.copy(alpha = 0.30f),
            )
            .testTag("loginButton"),
        colors = ButtonDefaults.buttonColors(
            containerColor = WebVpnColors.Cta,
            contentColor = Color.White,
            disabledContainerColor = Color(0xFFD9F0E1),
            disabledContentColor = Color(0xFF5F7D6D),
        ),
        border = BorderStroke(
            width = 1.5.dp,
            color = if (enabled) WebVpnColors.CtaDark else Color(0xFFC8E3D4),
        ),
        contentPadding = PaddingValues(horizontal = 16.dp),
        elevation = ButtonDefaults.buttonElevation(
            defaultElevation = 0.dp,
            pressedElevation = 0.dp,
            disabledElevation = 0.dp,
        ),
    ) {
        when {
            state.isLoading -> {
                CircularProgressIndicator(
                    modifier = Modifier.size(18.dp),
                    color = LocalContentColor.current,
                    strokeWidth = 2.dp,
                )
                Spacer(Modifier.width(10.dp))
                Text(
                    text = "正在登录…",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
            }

            state.cooldownSeconds > 0 -> {
                Icon(
                    painter = painterResource(R.drawable.ic_lock),
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    text = "请稍候 ${state.cooldownSeconds}s",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
            }

            else -> {
                Text(
                    text = "登录",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    letterSpacing = 1.sp,
                )
            }
        }
    }
}

@Composable
private fun WebVpnTextField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    placeholder: String,
    modifier: Modifier = Modifier,
    @DrawableRes leadingIcon: Int? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
    error: String? = null,
    enabled: Boolean = true,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier.fillMaxWidth(),
        enabled = enabled,
        singleLine = true,
        isError = error != null,
        textStyle = MaterialTheme.typography.bodyLarge.copy(color = WebVpnColors.TextPrimary),
        label = {
            Text(
                text = label,
                style = MaterialTheme.typography.bodyMedium,
            )
        },
        placeholder = {
            Text(
                text = placeholder,
                style = MaterialTheme.typography.bodyMedium,
                color = WebVpnColors.Slate400,
            )
        },
        leadingIcon = leadingIcon?.let { iconRes ->
            {
                Icon(
                    painter = painterResource(iconRes),
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                )
            }
        },
        trailingIcon = trailingIcon,
        supportingText = if (error != null) {
            {
                Text(
                    text = error,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        } else {
            null
        },
        visualTransformation = visualTransformation,
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        shape = RoundedCornerShape(16.dp),
        colors = OutlinedTextFieldDefaults.colors(
            focusedTextColor = WebVpnColors.TextPrimary,
            unfocusedTextColor = WebVpnColors.TextPrimary,
            disabledTextColor = WebVpnColors.TextSecondary,
            focusedContainerColor = WebVpnColors.FieldBg,
            unfocusedContainerColor = WebVpnColors.FieldBg,
            disabledContainerColor = WebVpnColors.FieldBg,
            cursorColor = WebVpnColors.Primary,
            errorCursorColor = WebVpnColors.ErrorText,
            focusedBorderColor = WebVpnColors.Primary,
            unfocusedBorderColor = WebVpnColors.Outline,
            disabledBorderColor = WebVpnColors.Outline.copy(alpha = 0.5f),
            errorBorderColor = WebVpnColors.ErrorText,
            focusedLabelColor = WebVpnColors.Primary,
            unfocusedLabelColor = WebVpnColors.TextSecondary,
            disabledLabelColor = WebVpnColors.TextSecondary.copy(alpha = 0.5f),
            errorLabelColor = WebVpnColors.ErrorText,
            focusedLeadingIconColor = WebVpnColors.Primary,
            unfocusedLeadingIconColor = WebVpnColors.Slate500,
            disabledLeadingIconColor = WebVpnColors.Slate400,
            errorLeadingIconColor = WebVpnColors.ErrorText,
            focusedTrailingIconColor = WebVpnColors.Primary,
            unfocusedTrailingIconColor = WebVpnColors.Slate500,
            disabledTrailingIconColor = WebVpnColors.Slate400,
            errorTrailingIconColor = WebVpnColors.ErrorText,
            focusedSupportingTextColor = WebVpnColors.ErrorText,
            unfocusedSupportingTextColor = WebVpnColors.ErrorText,
            errorSupportingTextColor = WebVpnColors.ErrorText,
        ),
    )
}

@Composable
private fun SecurityNote() {
    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(
                painter = painterResource(R.drawable.ic_lock),
                contentDescription = null,
                tint = WebVpnColors.TextSecondary.copy(alpha = 0.8f),
                modifier = Modifier.size(13.dp),
            )
            Spacer(Modifier.width(5.dp))
            Text(
                text = "密码经加密传输，不会保存在本机",
                style = MaterialTheme.typography.labelSmall,
                color = WebVpnColors.TextSecondary,
            )
        }
        Spacer(Modifier.height(6.dp))
        Text(
            text = "webvpn.gzist.edu.cn",
            style = MaterialTheme.typography.labelSmall,
            color = WebVpnColors.TextSecondary.copy(alpha = 0.75f),
        )
    }
}

@Composable
private fun HelpDialog(onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = Color.White,
        shape = RoundedCornerShape(24.dp),
        title = {
            Text(
                text = "登录帮助",
                style = MaterialTheme.typography.titleLarge,
                color = WebVpnColors.TextPrimary,
            )
        },
        text = {
            Column {
                HelpLine("账号", "使用学校统一身份认证的学号或工号。")
                Spacer(Modifier.height(10.dp))
                HelpLine("验证码", "连续登录失败后会出现验证码，输入图片中的字符，看不清可点“换一张”。")
                Spacer(Modifier.height(10.dp))
                HelpLine("安全", "密码经 AES 加密后发送，App 只记住账号，不会保存密码。")
                Spacer(Modifier.height(10.dp))
                HelpLine("门户", "登录成功后会打开 WebVPN 门户，可在其中访问校内系统。")
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = "知道了",
                    color = WebVpnColors.Primary,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        },
    )
}

@Composable
private fun HelpLine(title: String, body: String) {
    Column {
        Text(
            text = title,
            style = MaterialTheme.typography.labelLarge,
            color = WebVpnColors.Primary,
            fontWeight = FontWeight.SemiBold,
        )
        Text(
            text = body,
            style = MaterialTheme.typography.bodyMedium,
            color = WebVpnColors.TextSecondary,
        )
    }
}

@Composable
private fun ConfirmLoginDialog(
    confirming: Boolean,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = { if (!confirming) onDismiss() },
        containerColor = Color.White,
        shape = RoundedCornerShape(24.dp),
        icon = {
            Icon(
                painter = painterResource(R.drawable.ic_warning),
                contentDescription = null,
                tint = WebVpnColors.Primary,
                modifier = Modifier.size(28.dp),
            )
        },
        title = {
            Text(
                text = "账号已在其他设备登录",
                style = MaterialTheme.typography.titleLarge,
                color = WebVpnColors.TextPrimary,
                textAlign = TextAlign.Center,
            )
        },
        text = {
            Text(
                text = "继续登录将使其他已登录设备的会话下线。确定继续吗？",
                style = MaterialTheme.typography.bodyMedium,
                color = WebVpnColors.TextSecondary,
                textAlign = TextAlign.Center,
            )
        },
        confirmButton = {
            Button(
                onClick = onConfirm,
                enabled = !confirming,
                shape = RoundedCornerShape(14.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = WebVpnColors.Primary,
                    contentColor = Color.White,
                ),
            ) {
                if (confirming) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        color = Color.White,
                        strokeWidth = 2.dp,
                    )
                    Spacer(Modifier.width(8.dp))
                    Text("正在继续…")
                } else {
                    Text("继续登录")
                }
            }
        },
        dismissButton = {
            TextButton(
                onClick = onDismiss,
                enabled = !confirming,
            ) {
                Text(
                    text = "取消",
                    color = WebVpnColors.TextSecondary,
                )
            }
        },
    )
}

@Preview(showBackground = true, widthDp = 390, heightDp = 844, backgroundColor = 0xFFF0F9FF)
@Composable
private fun LoginScreenPreview() {
    WebVpnTheme {
        LoginScreen(
            state = LoginUiState(
                username = "20230001",
                password = "password",
                rememberAccount = true,
            ),
            onUsernameChange = {},
            onPasswordChange = {},
            onCaptchaChange = {},
            onRememberAccountChange = {},
            onLoginClick = {},
            onRefreshCaptcha = {},
            onConfirmContinue = {},
            onCancelConfirm = {},
        )
    }
}

@Preview(showBackground = true, widthDp = 390, heightDp = 844, backgroundColor = 0xFFF0F9FF)
@Composable
private fun LoginScreenCaptchaPreview() {
    WebVpnTheme {
        LoginScreen(
            state = LoginUiState(
                username = "20230001",
                password = "password",
                showCaptcha = true,
                captchaLoading = true,
                captchaFocusTick = 1,
                errorMessage = "账号或密码错误，请重新输入。",
                rememberAccount = true,
            ),
            onUsernameChange = {},
            onPasswordChange = {},
            onCaptchaChange = {},
            onRememberAccountChange = {},
            onLoginClick = {},
            onRefreshCaptcha = {},
            onConfirmContinue = {},
            onCancelConfirm = {},
        )
    }
}
