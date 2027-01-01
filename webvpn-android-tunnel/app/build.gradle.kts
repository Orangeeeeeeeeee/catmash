plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Keep the checked-in fallback sanitized. Real deployments inject the gateway
// host for local release builds:
//   gradle ... -PwvtunDefaultGatewayHost=<gateway-host>
val defaultGatewayHost = (findProperty("wvtunDefaultGatewayHost") as String?)
    ?.trim()
    ?.takeIf { it.isNotEmpty() }
    ?: "10.0.0.10"
require(defaultGatewayHost.none { ch -> ch == '"' || ch == '\\' || ch.isWhitespace() }) {
    "wvtunDefaultGatewayHost 不能包含引号、反斜线或空白"
}

android {
    namespace = "cn.edu.gzist.webvpntunnel"
    compileSdk = 35

    defaultConfig {
        applicationId = "cn.edu.gzist.webvpntunnel"
        minSdk = 26
        targetSdk = 35
        versionCode = 11
        versionName = "1.9.2"
        buildConfigField("String", "DEFAULT_GATEWAY_HOST", "\"$defaultGatewayHost\"")
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    packaging {
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }

    lint {
        abortOnError = false
    }
}

dependencies {
    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-graphics")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.animation:animation")

    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-ktx:2.8.7")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")

    debugImplementation("androidx.compose.ui:ui-tooling")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
    testImplementation("com.squareup.okhttp3:mockwebserver:4.12.0")
}
