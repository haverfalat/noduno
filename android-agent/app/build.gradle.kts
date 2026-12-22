plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val nodunoVersion: String = (project.findProperty("nodunoVersion") as String?)?.trim()?.takeIf { it.isNotEmpty() }
    ?: rootProject.file("../VERSION").takeIf { it.exists() }?.readText()?.trim()?.takeIf { it.isNotEmpty() }
    ?: "1.0.0"

val nodunoVersionCode: Int = (project.findProperty("nodunoVersionCode") as String?)?.toIntOrNull()
    ?: run {
        val parts = nodunoVersion.removePrefix("v").split(".", "-").mapNotNull { it.toIntOrNull() }
        when {
            parts.size >= 3 -> (parts[0] * 10000 + parts[1] * 100 + parts[2]).coerceAtLeast(1)
            parts.size == 2 -> (parts[0] * 100 + parts[1]).coerceAtLeast(1)
            parts.size == 1 -> parts[0].coerceAtLeast(1)
            else -> 1
        }
    }

android {
    namespace = "hu.oxf.noduno.agent"
    compileSdk = 34

    defaultConfig {
        applicationId = "hu.oxf.noduno.agent"
        minSdk = 26
        targetSdk = 34
        versionCode = nodunoVersionCode
        versionName = nodunoVersion
    }

    buildFeatures {
        buildConfig = true
    }
    signingConfigs {
        getByName("debug") {
            val ksPath = System.getenv("NODUNO_KEYSTORE")?.takeIf { it.isNotBlank() }
            storeFile = if (ksPath != null) file(ksPath) else rootProject.file("noduno-debug.keystore")
            storePassword = System.getenv("NODUNO_KEYSTORE_PASSWORD")?.takeIf { it.isNotBlank() } ?: "android"
            keyAlias = System.getenv("NODUNO_KEY_ALIAS")?.takeIf { it.isNotBlank() } ?: "noduno"
            keyPassword = System.getenv("NODUNO_KEY_PASSWORD")?.takeIf { it.isNotBlank() } ?: "android"
        }
    }
    buildTypes {
        debug {
            signingConfig = signingConfigs.getByName("debug")
        }
        release {
            isMinifyEnabled = false
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.8.1")
}
