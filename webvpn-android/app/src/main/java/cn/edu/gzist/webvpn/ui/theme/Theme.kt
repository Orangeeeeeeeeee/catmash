package cn.edu.gzist.webvpn.ui.theme

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

object WebVpnColors {
    val Primary = Color(0xFF0369A1)
    val PrimaryDark = Color(0xFF075985)
    val PrimaryDeep = Color(0xFF0C4A6E)
    val Sky500 = Color(0xFF0EA5E9)
    val Sky400 = Color(0xFF38BDF8)
    val Sky200 = Color(0xFFBAE6FD)
    val Sky100 = Color(0xFFE0F2FE)
    val Sky50 = Color(0xFFF0F9FF)
    val Cta = Color(0xFF22C55E)
    val CtaDark = Color(0xFF16A34A)
    val CtaTint = Color(0xFFDCFCE7)
    val TextPrimary = Color(0xFF0C4A6E)
    val TextSecondary = Color(0xFF47657D)
    val Slate500 = Color(0xFF64748B)
    val Slate400 = Color(0xFF94A3B8)
    val FieldBg = Color(0xFFF8FCFF)
    val Outline = Color(0xFFB9D9EA)
    val ErrorText = Color(0xFFC2410C)
    val ErrorBg = Color(0xFFFEF2E8)
    val ErrorBorder = Color(0xFFFED7AA)
    val White = Color(0xFFFFFFFF)
}

private val AppFont = FontFamily.SansSerif

private val AppTypography = Typography(
    headlineLarge = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Bold,
        fontSize = 28.sp,
        lineHeight = 36.sp,
        letterSpacing = (-0.3).sp,
    ),
    titleLarge = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.SemiBold,
        fontSize = 22.sp,
        lineHeight = 30.sp,
    ),
    titleMedium = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.SemiBold,
        fontSize = 17.sp,
        lineHeight = 24.sp,
    ),
    bodyLarge = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Normal,
        fontSize = 16.sp,
        lineHeight = 24.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 22.sp,
    ),
    bodySmall = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 18.sp,
    ),
    labelLarge = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Medium,
        fontSize = 15.sp,
        lineHeight = 22.sp,
    ),
    labelMedium = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
    labelSmall = TextStyle(
        fontFamily = AppFont,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
)

private val LightColors = lightColorScheme(
    primary = WebVpnColors.Primary,
    onPrimary = WebVpnColors.White,
    primaryContainer = WebVpnColors.Sky100,
    onPrimaryContainer = WebVpnColors.PrimaryDeep,
    secondary = WebVpnColors.Sky500,
    onSecondary = WebVpnColors.White,
    secondaryContainer = WebVpnColors.Sky100,
    onSecondaryContainer = WebVpnColors.PrimaryDeep,
    tertiary = WebVpnColors.Cta,
    onTertiary = WebVpnColors.White,
    background = WebVpnColors.Sky50,
    onBackground = WebVpnColors.TextPrimary,
    surface = WebVpnColors.White,
    onSurface = WebVpnColors.TextPrimary,
    surfaceVariant = WebVpnColors.FieldBg,
    onSurfaceVariant = WebVpnColors.TextSecondary,
    outline = WebVpnColors.Outline,
    outlineVariant = WebVpnColors.Sky200,
    error = WebVpnColors.ErrorText,
    onError = WebVpnColors.White,
    errorContainer = WebVpnColors.ErrorBg,
    onErrorContainer = WebVpnColors.ErrorText,
    scrim = Color(0x66000000),
)

private val AppShapes = Shapes(
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(18.dp),
    large = RoundedCornerShape(28.dp),
)

@Composable
fun WebVpnTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = LightColors,
        typography = AppTypography,
        shapes = AppShapes,
        content = content,
    )
}
