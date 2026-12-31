package cn.edu.gzist.webvpntunnel.ui.theme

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

/**
 * CatMash design tokens shared with the web and router UI.
 *
 * Warm paper background, white cards, deep navy text, orange accent and
 * semantic status colours. No gradients and no shadows.
 */
object TunnelPalette {
    val Background = Color(0xFFF6F5F2)
    val Surface = Color(0xFFFFFFFF)
    val SurfaceMuted = Color(0xFFF1EFEA)
    val Border = Color(0xFFE8E3DA)
    val BorderStrong = Color(0xFFD8D4CC)

    val TextPrimary = Color(0xFF1F2B4D)
    val TextSecondary = Color(0xFF626C7E)
    val TextMuted = Color(0xFF99A1AF)

    val Accent = Color(0xFFF9923B)
    val AccentStrong = Color(0xFFB85A16)
    val AccentSoft = Color(0xFFFFF1E4)
    val Primary = Color(0xFF1F2B4D)
    val PrimaryPressed = Color(0xFF2B3A63)
    val OnPrimary = Color(0xFFFFFFFF)

    val Success = Color(0xFF1D8A5B)
    val SuccessSoft = Color(0xFFE8F5EE)
    val Danger = Color(0xFFC13B33)
    val DangerSoft = Color(0xFFFBECEA)
    val Warning = Color(0xFFA76712)
    val WarningSoft = Color(0xFFFBF1E1)
    val Info = Color(0xFF2A6FA8)
    val InfoSoft = Color(0xFFEAF3FA)
}

private val TunnelFont = FontFamily.SansSerif

private val TunnelTypography = Typography(
    // Display 28 / 34 — large status and page hero text.
    headlineLarge = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.Bold,
        fontSize = 28.sp,
        lineHeight = 34.sp,
    ),
    // Heading 20 / 26 — page titles.
    headlineMedium = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.Bold,
        fontSize = 20.sp,
        lineHeight = 26.sp,
    ),
    // Title 16 / 22 — section and list item titles.
    titleLarge = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.SemiBold,
        fontSize = 16.sp,
        lineHeight = 22.sp,
    ),
    // Button / emphasized small title 15 / 20.
    titleMedium = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 20.sp,
    ),
    // Body 14 / 20.
    bodyLarge = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 20.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 20.sp,
    ),
    // Caption 12 / 16.
    bodySmall = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
    labelLarge = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 20.sp,
    ),
    labelMedium = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.SemiBold,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
    labelSmall = TextStyle(
        fontFamily = TunnelFont,
        fontWeight = FontWeight.Medium,
        fontSize = 11.sp,
        lineHeight = 15.sp,
    ),
)

private val TunnelLightColors = lightColorScheme(
    primary = TunnelPalette.Primary,
    onPrimary = TunnelPalette.OnPrimary,
    primaryContainer = TunnelPalette.AccentSoft,
    onPrimaryContainer = TunnelPalette.AccentStrong,
    secondary = TunnelPalette.Accent,
    onSecondary = TunnelPalette.TextPrimary,
    secondaryContainer = TunnelPalette.AccentSoft,
    onSecondaryContainer = TunnelPalette.AccentStrong,
    tertiary = TunnelPalette.Success,
    onTertiary = Color.White,
    tertiaryContainer = TunnelPalette.SuccessSoft,
    onTertiaryContainer = TunnelPalette.Success,
    background = TunnelPalette.Background,
    onBackground = TunnelPalette.TextPrimary,
    surface = TunnelPalette.Surface,
    onSurface = TunnelPalette.TextPrimary,
    surfaceVariant = TunnelPalette.SurfaceMuted,
    onSurfaceVariant = TunnelPalette.TextSecondary,
    outline = TunnelPalette.BorderStrong,
    outlineVariant = TunnelPalette.Border,
    error = TunnelPalette.Danger,
    onError = Color.White,
    errorContainer = TunnelPalette.DangerSoft,
    onErrorContainer = TunnelPalette.Danger,
    scrim = Color(0x661F2B4D),
)

private val TunnelShapes = Shapes(
    extraSmall = RoundedCornerShape(12.dp),
    small = RoundedCornerShape(14.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(20.dp),
    extraLarge = RoundedCornerShape(24.dp),
)

@Composable
fun TunnelTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = TunnelLightColors,
        typography = TunnelTypography,
        shapes = TunnelShapes,
        content = content,
    )
}
